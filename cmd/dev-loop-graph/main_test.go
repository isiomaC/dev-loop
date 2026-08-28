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
