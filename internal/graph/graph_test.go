package graph

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestParseAndRejectCycle(t *testing.T) {
	_, err := Parse(strings.NewReader("## Nodes\n- [ ] a\n  **Agent:** tester\n  **Scope:** A\n  **Depends:** [b]\n- [ ] b\n  **Agent:** tester\n  **Scope:** B\n  **Depends:** [a]\n"))
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestParseRejectsReadNotWrittenByDirectDependency(t *testing.T) {
	_, err := Parse(strings.NewReader("## Nodes\n- [ ] a\n  **Agent:** tester\n  **Scope:** A\n  **Depends:** []\n  **Writes:** [a.out]\n- [ ] b\n  **Agent:** tester\n  **Scope:** B\n  **Depends:** []\n  **Writes:** [b.out]\n- [ ] c\n  **Agent:** tester\n  **Scope:** C\n  **Depends:** [a]\n  **Reads:** [b.out]\n"))
	if err == nil || !strings.Contains(err.Error(), "direct dependencies") {
		t.Fatalf("expected reads validation, got %v", err)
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

func TestLayerUsesOnlyOriginallyDeclaredReads(t *testing.T) {
	g := &Graph{Nodes: []*Node{{ID: "a", Writes: []string{"a.keep", "a.skip"}}, {ID: "b", Writes: []string{"b.keep"}}, {ID: "final", Depends: []string{"a", "b"}, Reads: []string{"a.keep"}}}}
	Layer(g, 1)
	if got := g.ByID("final__batch_1").Reads; !reflect.DeepEqual(got, []string{"a.keep"}) {
		t.Fatalf("batch reads %#v", got)
	}
	if got := g.ByID("final__batch_2").Reads; len(got) != 0 {
		t.Fatalf("undeclared batch reads %#v", got)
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

func TestKnowledgeFoldKeepsPerFactProvenanceAndStaleness(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "x.go")
	_ = os.WriteFile(p, []byte("one"), 0600)
	sha1, _ := FileSHA(p)
	kg := NewKnowledge(filepath.Join(d, "kg"), d)
	_ = kg.AppendEntities([]Entity{{ID: "x.go", Type: "file", Facts: map[string]any{"old": "v1", "stable": true}, FileSHA: sha1, SourceNode: "one", At: "2026-01-01T00:00:00Z"}})
	_ = os.WriteFile(p, []byte("two"), 0600)
	sha2, _ := FileSHA(p)
	_ = kg.AppendEntities([]Entity{{ID: "x.go", Type: "file", Facts: map[string]any{"old": "v2"}, FileSHA: sha2, SourceNode: "two", At: "2026-01-02T00:00:00Z"}})
	ents, _ := kg.CurrentEntities(false)
	if len(ents) != 1 || len(ents[0].Facts) != 1 || ents[0].Facts["old"] != "v2" || ents[0].SourceNode != "two" {
		t.Fatalf("fold leaked stale sibling fact: %#v", ents)
	}
}

func TestKBResumeRecoversRunningAndRejectsDifferentPlan(t *testing.T) {
	d := t.TempDir()
	kb := NewKB(d)
	g := &Graph{Nodes: []*Node{{ID: "a"}}}
	if err := kb.InitPlan(g, "hash-one", "plan.md"); err != nil {
		t.Fatal(err)
	}
	idx, _ := kb.Load()
	v := idx.Nodes["a"]
	v.Status = Running
	idx.Nodes["a"] = v
	_ = kb.Save(idx)
	idx, err := kb.Resume(g, "hash-one", "plan.md")
	if err != nil {
		t.Fatal(err)
	}
	if idx.Nodes["a"].Status != Pending {
		t.Fatalf("running not recovered: %#v", idx)
	}
	if _, err = kb.Resume(g, "hash-two", "plan.md"); err == nil {
		t.Fatal("expected plan mismatch")
	}
}

func TestKBResumeKeepsIntegrating(t *testing.T) {
	d := t.TempDir()
	kb := NewKB(d)
	g := &Graph{Nodes: []*Node{{ID: "a"}}}
	if err := kb.InitPlan(g, "h", "p.md"); err != nil {
		t.Fatal(err)
	}
	idx, _ := kb.Load()
	v := idx.Nodes["a"]
	v.Status = Integrating
	idx.Nodes["a"] = v
	_ = kb.Save(idx)
	idx, err := kb.Resume(g, "h", "p.md")
	if err != nil {
		t.Fatal(err)
	}
	if idx.Nodes["a"].Status != Integrating {
		t.Fatalf("integrating status must survive resume: %#v", idx.Nodes["a"])
	}
}

func TestInitPlanCheckedNodeWithoutArtifactsIsPending(t *testing.T) {
	d := t.TempDir()
	kb := NewKB(d)
	g := &Graph{Nodes: []*Node{{ID: "a", Done: true, Writes: []string{"a.out"}}, {ID: "b", Done: true}}}
	if err := kb.InitPlan(g, "h", "p.md"); err != nil {
		t.Fatal(err)
	}
	idx, err := kb.Load()
	if err != nil {
		t.Fatal(err)
	}
	if idx.Nodes["a"].Status != Pending {
		t.Fatalf("checked node with no kb artifacts must be pending, got %s", idx.Nodes["a"].Status)
	}
	if idx.Nodes["b"].Status != Done {
		t.Fatalf("checked node without declared writes is satisfied, got %s", idx.Nodes["b"].Status)
	}
}

func TestInitPlanCheckedNodeWithArtifactsStaysDone(t *testing.T) {
	d := t.TempDir()
	kb := NewKB(d)
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(KeyPath(d, "a.out"), []byte(`{"node_id":"a"}`), 0600); err != nil {
		t.Fatal(err)
	}
	g := &Graph{Nodes: []*Node{{ID: "a", Done: true, Writes: []string{"a.out"}}}}
	if err := kb.InitPlan(g, "h", "p.md"); err != nil {
		t.Fatal(err)
	}
	idx, _ := kb.Load()
	if idx.Nodes["a"].Status != Done {
		t.Fatalf("checked node with artifacts must stay done, got %s", idx.Nodes["a"].Status)
	}
}

func TestKnowledgeConcurrentBatchesRemainValid(t *testing.T) {
	d := t.TempDir()
	kg := NewKnowledge(filepath.Join(d, "kg"), d)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := kg.AppendBatch([]Entity{{ID: fmt.Sprintf("e%d", i), Type: "task", Facts: map[string]any{"v": i}, At: "2026-01-01T00:00:00Z"}}, []Relation{{From: fmt.Sprintf("e%d", i), Predicate: "links", To: "root", At: "2026-01-01T00:00:00Z"}}); err != nil {
				t.Errorf("append: %v", err)
			}
		}()
	}
	wg.Wait()
	es, err := readLines[Entity](filepath.Join(kg.Dir, "entities.jsonl"))
	if err != nil || len(es) != 40 {
		t.Fatalf("entities %d %v", len(es), err)
	}
	rs, err := readLines[Relation](filepath.Join(kg.Dir, "relations.jsonl"))
	if err != nil || len(rs) != 40 {
		t.Fatalf("relations %d %v", len(rs), err)
	}
}
