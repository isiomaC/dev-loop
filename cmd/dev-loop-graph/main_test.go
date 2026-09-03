package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadConfigIncludesExistingHardStops(t *testing.T) {
	t.Setenv("MAX_ITERS", "7")
	t.Setenv("MAX_MINUTES", "9")
	c := loadConfig(t.TempDir(), nil)
	if c.Iters != 7 || c.Minutes != 9 {
		t.Fatalf("hard stops not loaded: %#v", c)
	}
}

func TestBudgetExceeded(t *testing.T) {
	start := time.Now().Add(-2 * time.Minute)
	if budgetError(config{Iters: 1, Minutes: 1}, 2, start) == nil {
		t.Fatal("expected budget error")
	}
}

func TestPlanCommandsOverrideConfig(t *testing.T) {
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, ".devloop"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, ".devloop", "config.sh"), []byte("CHECKER_CMD=config\nGRAPH_BATCH_SIZE=99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := loadConfig(d, map[string]string{"CHECKER_CMD": "plan", "GRAPH_BATCH_SIZE": "7"})
	if command(c, "CHECKER_CMD") != "plan" || c.Batch != 7 {
		t.Fatalf("plan did not override config: %#v", c)
	}
}

func TestContinueRequiresDevloopBranch(t *testing.T) {
	d := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "Test"}} {
		cmd := exec.Command("git", append([]string{"-C", d}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := os.WriteFile(filepath.Join(d, "seed"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", d, "add", "seed").CombinedOutput(); err != nil {
		t.Fatalf("add: %s", out)
	}
	if out, err := exec.Command("git", "-C", d, "commit", "-qm", "init").CombinedOutput(); err != nil {
		t.Fatalf("commit: %s", out)
	}
	if err := ensureGraphBranch(d, true); err == nil {
		t.Fatal("expected --continue to reject the starting branch")
	}
	if err := ensureGraphBranch(d, false); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "-C", d, "branch", "--show-current").Output()
	if !strings.HasPrefix(strings.TrimSpace(string(out)), "devloop/") {
		t.Fatalf("branch %q", out)
	}
}

func TestMarkDoneAnchoredPrefixIds(t *testing.T) {
	d := t.TempDir()
	plan := filepath.Join(d, "GRAPH.md")
	content := "## Nodes\n- [ ] audit\n  **Agent:** tester\n  **Scope:** A\n- [ ] audit_routes\n  **Agent:** tester\n  **Scope:** B\n"
	if err := os.WriteFile(plan, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := markDone(plan, "audit"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(plan)
	s := string(b)
	if !strings.Contains(s, "- [x] audit\n") || !strings.Contains(s, "- [ ] audit_routes\n") {
		t.Fatalf("marking audit cross-checked audit_routes:\n%s", s)
	}
	if err := markDone(plan, "audit_routes"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(plan)
	s = string(b)
	if strings.Count(s, "- [x] ") != 2 || strings.Count(s, "- [ ] ") != 0 {
		t.Fatalf("both nodes should end checked, plan intact:\n%s", s)
	}
	// Marking an already-checked node is a no-op success (crash-resume needs it).
	if err := markDone(plan, "audit"); err != nil {
		t.Fatalf("markDone on checked node must be a no-op success: %v", err)
	}
	if err := markDone(plan, "missing"); err == nil {
		t.Fatal("expected error for unknown node")
	}
}

func TestMarkDoneAnchoredEndOfLine(t *testing.T) {
	d := t.TempDir()
	plan := filepath.Join(d, "GRAPH.md")
	if err := os.WriteFile(plan, []byte("- [ ] audit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := markDone(plan, "audit"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(plan)
	if string(b) != "- [x] audit" {
		t.Fatalf("got %q", b)
	}
}

func TestOutputSummaryPrefersExplicitLineAndCapsFallback(t *testing.T) {
	if got := outputSummary("noise\nOUTPUT_SUMMARY: the summary\nmore noise"); got != "the summary" {
		t.Fatalf("explicit summary: %q", got)
	}
	big := strings.Repeat("x", 250)
	long := ""
	for i := 0; i < 30; i++ {
		long += big + "\n"
	}
	got := outputSummary(long)
	if len(got) != 4000 {
		t.Fatalf("fallback summary length %d, want 4000", len(got))
	}
	if outputSummary("") != "" {
		t.Fatalf("empty output should give empty summary")
	}
}

func TestEnsureGraphBranchRetriesOnCollision(t *testing.T) {
	d := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "Test"}} {
		cmd := exec.Command("git", append([]string{"-C", d}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := os.WriteFile(filepath.Join(d, "seed"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", d, "add", "seed").CombinedOutput(); err != nil {
		t.Fatalf("add: %s", out)
	}
	if out, err := exec.Command("git", "-C", d, "commit", "-qm", "init").CombinedOutput(); err != nil {
		t.Fatalf("commit: %s", out)
	}
	if err := ensureGraphBranch(d, false); err != nil {
		t.Fatal(err)
	}
	first, _ := exec.Command("git", "-C", d, "branch", "--show-current").Output()
	// A second call within the same second collides on the timestamp name;
	// it must retry with a unique suffix instead of failing.
	if err := ensureGraphBranch(d, false); err != nil {
		t.Fatal(err)
	}
	second, _ := exec.Command("git", "-C", d, "branch", "--show-current").Output()
	if strings.TrimSpace(string(first)) == strings.TrimSpace(string(second)) {
		t.Fatalf("collision not resolved: %q vs %q", first, second)
	}
}

func TestBudgetCountsDispatchRoundsOnly(t *testing.T) {
	// A run with 80 independent nodes only consumes a handful of dispatch
	// rounds under the default MAX_ITERS budget, not one per result.
	c := config{Iters: 50, Minutes: 180}
	start := time.Now()
	if err := budgetError(c, 4, start); err != nil {
		t.Fatalf("80-node wave should fit the default budget: %v", err)
	}
	if err := budgetError(c, 51, start); err == nil {
		t.Fatal("expected MAX_ITERS error")
	}
}
