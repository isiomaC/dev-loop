package graph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func BuildPrompt(root string, n *Node, kb *KB, kg *Knowledge, includeKnowledge bool) (string, error) {
	parts := []string{}
	for _, p := range []string{filepath.Join(root, ".devloop", "agents", n.Agent+".md"), filepath.Join(root, ".devloop", "dispatch", n.Agent+".md")} {
		b, e := os.ReadFile(p)
		if e != nil {
			return "", e
		}
		parts = append(parts, string(b))
	}
	parts = append(parts, fmt.Sprintf("# Graph node\nID: %s\nScope: %s\nVerify:\n- %s", n.ID, n.Scope, strings.Join(n.Verify, "\n- ")))
	if len(n.Reads) > 0 {
		parts = append(parts, "# Declared upstream context")
		for _, key := range n.Reads {
			e, err := kb.Read(key)
			if err != nil {
				return "", fmt.Errorf("read kb key %s: %w", key, err)
			}
			b, _ := json.Marshal(map[string]any{"key": key, "output_summary": e.OutputSummary, "files_changed": e.FilesChanged})
			parts = append(parts, string(b))
		}
	}
	if includeKnowledge {
		es, err := kg.CurrentEntities(false)
		if err != nil {
			return "", err
		}
		for _, e := range es {
			if strings.Contains(n.Scope, e.ID) {
				b, _ := json.Marshal(e)
				parts = append(parts, "# Fresh project knowledge\n"+string(b))
			}
		}
	}
	return strings.Join(parts, "\n\n"), nil
}
