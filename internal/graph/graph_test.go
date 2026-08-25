package graph

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseAndRejectCycle(t *testing.T) {
	_, err := Parse(strings.NewReader("## Nodes\n- [ ] a\n  **Agent:** tester\n  **Scope:** A\n  **Depends:** [b]\n- [ ] b\n  **Agent:** tester\n  **Scope:** B\n  **Depends:** [a]\n"))
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestReadyMixedStatusesAndLocks(t *testing.T) {
	g := &Graph{Nodes: []*Node{{ID: "a", Depends: []string{"done"}, Locks: []string{"shared"}}, {ID: "b", Depends: []string{"done"}, Locks: []string{"shared"}}, {ID: "blocked", Depends: []string{"failed"}}}}
	status := map[string]Status{"done": Done, "failed": Escalated, "a": Pending, "b": Pending, "blocked": Pending}
	r, blocked := Ready(g, status, nil, 0)
	if len(r) != 1 || r[0].ID != "a" {
		t.Fatalf("lock filter result: %#v", r)
	}
	if blocked["blocked"] != "failed" {
		t.Fatalf("blocked: %#v", blocked)
	}
}

func TestLayerFanIn(t *testing.T) {
	deps := make([]string, 80)
	nodes := make([]*Node, 80)
	for i := range deps {
		deps[i] = string(rune('a'+i/26)) + string(rune('a'+i%26))
		nodes[i] = &Node{ID: deps[i], Writes: []string{deps[i] + ".out"}}
	}
	nodes = append(nodes, &Node{ID: "final", Depends: deps, Reads: []string{"raw"}})
	g := &Graph{Nodes: nodes}
	Layer(g, 30)
	if len(g.Nodes) != 84 {
		t.Fatalf("want 84 nodes, got %d", len(g.Nodes))
	}
	final := g.ByID("final")
	if len(final.Depends) != 3 || len(final.Reads) != 3 {
		t.Fatalf("final: %#v", final)
	}
	for _, r := range final.Reads {
		if !strings.Contains(r, "batch_") {
			t.Fatalf("raw read survived: %s", r)
		}
	}
}

func TestKBWriteRead(t *testing.T) {
	d := t.TempDir()
	kb := NewKB(d)
	n := &Node{ID: "audit", Writes: []string{"routes.audit"}}
	if err := kb.Init(&Graph{Nodes: []*Node{n}}); err != nil {
		t.Fatal(err)
	}
	e := Entry{NodeID: "audit", Status: "pass", OutputSummary: "ok", FilesChanged: []string{"a.go"}, VerifyResult: "pass"}
	if err := kb.Complete(n, e); err != nil {
		t.Fatal(err)
	}
	got, err := kb.Read("routes.audit")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.FilesChanged, e.FilesChanged) {
		t.Fatalf("got %#v", got)
	}
	if filepath.Base(KeyPath(d, "routes.audit")) != "routes.audit.json" {
		t.Fatal("key compatibility")
	}
}

func TestKnowledgeFoldStalenessAndCompact(t *testing.T) {
	d := t.TempDir()
	file := filepath.Join(d, "x.go")
	_ = os.WriteFile(file, []byte("one"), 0600)
	kg := NewKnowledge(filepath.Join(d, ".devloop", "knowledge"), d)
	sha, _ := FileSHA(file)
	if err := kg.AppendEntities([]Entity{{ID: "x.go", Type: "file", Facts: map[string]any{"v": 1}, FileSHA: sha, At: "2026-01-01T00:00:00Z"}, {ID: "x.go", Type: "file", Facts: map[string]any{"v": 2}, FileSHA: sha, At: "2026-01-02T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	ents, _ := kg.CurrentEntities(false)
	if ents[0].Facts["v"].(float64) != 2 {
		t.Fatalf("fold: %#v", ents)
	}
	_ = os.WriteFile(file, []byte("two"), 0600)
	ents, _ = kg.CurrentEntities(false)
	if len(ents) != 0 {
		t.Fatalf("stale included: %#v", ents)
	}
	if _, err := kg.Compact(); err != nil {
		t.Fatal(err)
	}
}
