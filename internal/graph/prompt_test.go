package graph

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildPromptIncludesOnlyDeclaredKBAndFreshKnowledge(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, ".devloop", "agents"), 0755)
	os.MkdirAll(filepath.Join(d, ".devloop", "dispatch"), 0755)
	os.WriteFile(filepath.Join(d, ".devloop", "agents", "tester.md"), []byte("PERSONA"), 0600)
	os.WriteFile(filepath.Join(d, ".devloop", "dispatch", "tester.md"), []byte("DISPATCH"), 0600)
	kb := NewKB(filepath.Join(d, ".devloop", "kb"))
	kb.Init(&Graph{Nodes: []*Node{{ID: "up", Writes: []string{"wanted", "secret"}}, {ID: "n", Reads: []string{"wanted"}}}})
	kb.Complete(&Node{ID: "up", Writes: []string{"wanted"}}, Entry{NodeID: "up", OutputSummary: "VISIBLE", FilesChanged: []string{"x.go"}})
	os.WriteFile(KeyPath(kb.Dir, "secret"), []byte(`{"output_summary":"HIDDEN"}`), 0600)
	os.WriteFile(filepath.Join(d, "x.go"), []byte("x"), 0600)
	sha, _ := FileSHA(filepath.Join(d, "x.go"))
	kg := NewKnowledge(filepath.Join(d, ".devloop", "knowledge"), d)
	kg.AppendEntities([]Entity{{ID: "x.go", Type: "file", Facts: map[string]any{"known": true}, FileSHA: sha, At: "2026-01-01T00:00:00Z"}})
	p, err := BuildPrompt(d, &Node{ID: "n", Agent: "tester", Scope: "inspect x.go", Reads: []string{"wanted"}}, kb, kg, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p, "VISIBLE") || !strings.Contains(p, "known") || strings.Contains(p, "HIDDEN") {
		t.Fatalf("prompt: %s", p)
	}
}
