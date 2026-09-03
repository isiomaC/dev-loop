package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/isiomaC/dev-loop/internal/graph"
)

type config struct {
	Batch, Max, Retries int
	Iters, Minutes      int
	Include             bool
	Extractor           string
	Commands            map[string]string
}

func envInt(k string, d int) int {
	v, _ := strconv.Atoi(os.Getenv(k))
	if v > 0 {
		return v
	}
	return d
}
func loadConfig(root string, cmds map[string]string) config {
	c := config{Batch: envInt("GRAPH_BATCH_SIZE", 30), Max: envInt("GRAPH_MAX_CONCURRENT", 0), Retries: envInt("PER_TASK_MAX_RETRIES", 4), Iters: envInt("MAX_ITERS", 50), Minutes: envInt("MAX_MINUTES", 180), Include: os.Getenv("GRAPH_KB_INCLUDE_KNOWLEDGE") != "false", Extractor: os.Getenv("EXTRACTOR_MODE"), Commands: map[string]string{}}
	if c.Extractor == "" {
		c.Extractor = "separate"
	}
	p := filepath.Join(root, ".devloop", "config.sh")
	f, e := os.Open(p)
	if e == nil {
		defer f.Close()
		s := bufio.NewScanner(f)
		for s.Scan() {
			line := strings.TrimSpace(s.Text())
			if strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			x := strings.SplitN(line, "=", 2)
			v := strings.Trim(strings.TrimSpace(x[1]), "\"'")
			c.Commands[x[0]] = v
		}
		if v := c.Commands["GRAPH_BATCH_SIZE"]; v != "" {
			c.Batch, _ = strconv.Atoi(v)
		}
		if v := c.Commands["GRAPH_MAX_CONCURRENT"]; v != "" {
			c.Max, _ = strconv.Atoi(v)
		}
		if v := c.Commands["PER_TASK_MAX_RETRIES"]; v != "" {
			c.Retries, _ = strconv.Atoi(v)
		}
		if v := c.Commands["MAX_ITERS"]; v != "" {
			c.Iters, _ = strconv.Atoi(v)
		}
		if v := c.Commands["MAX_MINUTES"]; v != "" {
			c.Minutes, _ = strconv.Atoi(v)
		}
		if v := c.Commands["GRAPH_KB_INCLUDE_KNOWLEDGE"]; v != "" {
			c.Include = v != "false"
		}
		if v := c.Commands["EXTRACTOR_MODE"]; v != "" {
			c.Extractor = v
		}
	}
	for k, v := range cmds {
		c.Commands[k] = v
	}
	if v := c.Commands["GRAPH_BATCH_SIZE"]; v != "" {
		c.Batch, _ = strconv.Atoi(v)
	}
	if v := c.Commands["GRAPH_MAX_CONCURRENT"]; v != "" {
		c.Max, _ = strconv.Atoi(v)
	}
	if v := c.Commands["PER_TASK_MAX_RETRIES"]; v != "" {
		c.Retries, _ = strconv.Atoi(v)
	}
	if v := c.Commands["MAX_ITERS"]; v != "" {
		c.Iters, _ = strconv.Atoi(v)
	}
	if v := c.Commands["MAX_MINUTES"]; v != "" {
		c.Minutes, _ = strconv.Atoi(v)
	}
	if v := c.Commands["GRAPH_KB_INCLUDE_KNOWLEDGE"]; v != "" {
		c.Include = v != "false"
	}
	if v := c.Commands["EXTRACTOR_MODE"]; v != "" {
		c.Extractor = v
	}
	// Accept the EXTRACTOR_CMD key used by the other graph engines as an
	// alias for AGENT_CMD_EXTRACTOR so one config.sh works across engines.
	if c.Commands["AGENT_CMD_EXTRACTOR"] == "" && c.Commands["EXTRACTOR_CMD"] != "" {
		c.Commands["AGENT_CMD_EXTRACTOR"] = c.Commands["EXTRACTOR_CMD"]
	}
	return c
}

// budgetError enforces the two hard stops. iter only counts rounds in which
// at least one node was dispatched, so MAX_ITERS bounds actual dispatches,
// not loop turns spent waiting for results.
func budgetError(c config, iter int, started time.Time) error {
	if c.Iters > 0 && iter > c.Iters {
		return fmt.Errorf("MAX_ITERS exceeded (%d)", c.Iters)
	}
	if c.Minutes > 0 && time.Since(started) >= time.Duration(c.Minutes)*time.Minute {
		return fmt.Errorf("MAX_MINUTES exceeded (%d)", c.Minutes)
	}
	return nil
}
func command(c config, key string) string {
	if v := c.Commands[key]; v != "" {
		return v
	}
	return c.Commands["AGENT_CMD"]
}

// shell runs a command bounded by the caller's context. On cancellation the
// entire process group is killed so orphaned grandchildren cannot hold the
// output pipes open and block CombinedOutput forever.
func shell(ctx context.Context, root, cmd, input string) (string, error) {
	if cmd == "" {
		return "", errors.New("agent command is not configured")
	}
	x := exec.CommandContext(ctx, "sh", "-c", cmd)
	x.Dir = root
	x.Stdin = strings.NewReader(input)
	x.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	x.Cancel = func() error {
		if x.Process == nil {
			return os.ErrProcessDone
		}
		return syscall.Kill(-x.Process.Pid, syscall.SIGKILL)
	}
	x.WaitDelay = 30 * time.Second
	b, e := x.CombinedOutput()
	if e != nil && ctx.Err() == context.DeadlineExceeded {
		return string(b), fmt.Errorf("command timed out: %w", e)
	}
	return string(b), e
}

// budgetCtx derives a per-call deadline from the remaining MAX_MINUTES budget
// so no single subprocess can run away with the whole run.
func budgetCtx(parent context.Context, c config, started time.Time) (context.Context, context.CancelFunc) {
	if c.Minutes <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, time.Duration(c.Minutes)*time.Minute-time.Since(started))
}
func appendState(root, title, body string) error {
	p := filepath.Join(root, ".devloop", "STATE.md")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "\n## %s\n\n%s\n", title, body)
	return err
}

// markDone flips the plan checkbox for node id from `- [ ]` to `- [x]`. The
// match is anchored to the start of a checkbox line so ids that prefix other
// ids (audit vs audit_routes) can never cross-check each other. Marking an
// already-checked node is a no-op success — crash-resume and pre-checked
// plans rely on that.
func markDone(path, id string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	s := string(b)
	re := regexp.MustCompile("(?m)^- \\[ \\] " + regexp.QuoteMeta(id) + "(\\s|$)")
	loc := re.FindStringIndex(s)
	if loc == nil {
		checked := regexp.MustCompile("(?m)^- \\[[xX]\\] " + regexp.QuoteMeta(id) + "(\\s|$)")
		if checked.MatchString(s) {
			return nil // already checked
		}
		return fmt.Errorf("node %s checkbox not found", id)
	}
	s = s[:loc[0]] + "- [x] " + id + strings.TrimPrefix(s[loc[0]:loc[1]], "- [ ] "+id) + s[loc[1]:]
	return os.WriteFile(path, []byte(s), 0644)
}

// outputSummary prefers an explicit OUTPUT_SUMMARY: line from the agent's
// output; otherwise it falls back to the final 20 lines capped at 4000 chars
// (mirrors the bash implementation).
func outputSummary(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "OUTPUT_SUMMARY:"); ok {
			return strings.TrimLeft(v, " \t\r")
		}
	}
	lines := strings.Split(out, "\n")
	if len(lines) > 20 {
		lines = lines[len(lines)-20:]
	}
	s := strings.Join(lines, "\n")
	if len(s) > 4000 {
		s = s[:4000]
	}
	return s
}

type extraction struct {
	Entities  []graph.Entity   `json:"entities"`
	Relations []graph.Relation `json:"relations"`
}

func extract(ctx context.Context, root string, c config, n *graph.Node, out, diff string, changed []string, kg *graph.Knowledge) error {
	if c.Extractor == "inline" {
		now := time.Now().UTC().Format(time.RFC3339)
		run := time.Now().UTC().Format("20060102-1504")
		entities := []graph.Entity{}
		for _, path := range changed {
			sha, err := graph.FileSHA(filepath.Join(root, path))
			if err == nil {
				entities = append(entities, graph.Entity{ID: path, Type: "file", Facts: map[string]any{"reviewed_by_dev_loop": true}, FileSHA: sha, SourceNode: n.ID, RunID: run, At: now})
			}
		}
		return kg.AppendBatch(entities, nil)
	}
	cmd := command(c, "AGENT_CMD_EXTRACTOR")
	if cmd == "" {
		return errors.New("extractor command is not configured")
	}
	prompt := "Emit JSON only: {\"entities\":[],\"relations\":[]}. Extract durable facts from this exact accepted diff.\nNode: " + n.ID + "\nOutput:\n" + out + "\nExact diff:\n" + diff
	raw, e := shell(ctx, root, cmd, prompt)
	if e != nil {
		return e
	}
	var x extraction
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&x); err != nil {
		return fmt.Errorf("invalid extractor schema: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	run := time.Now().UTC().Format("20060102-1504")
	changedSet := map[string]bool{}
	for _, p := range changed {
		changedSet[filepath.Clean(p)] = true
	}
	for i := range x.Entities {
		if x.Entities[i].ID == "" || x.Entities[i].Type == "" || len(x.Entities[i].Facts) == 0 {
			return errors.New("invalid extractor entity")
		}
		if filepath.IsAbs(x.Entities[i].ID) || strings.HasPrefix(filepath.Clean(x.Entities[i].ID), "..") {
			return fmt.Errorf("unsafe extractor entity path %s", x.Entities[i].ID)
		}
		if x.Entities[i].Type == "file" && !changedSet[filepath.Clean(x.Entities[i].ID)] {
			return fmt.Errorf("extractor file %s not present in accepted diff", x.Entities[i].ID)
		}
		x.Entities[i].SourceNode = n.ID
		x.Entities[i].RunID = run
		x.Entities[i].At = now
		if x.Entities[i].Type == "file" {
			sha, err := graph.FileSHA(filepath.Join(root, x.Entities[i].ID))
			if err != nil {
				return fmt.Errorf("hash extractor file %s: %w", x.Entities[i].ID, err)
			}
			x.Entities[i].FileSHA = sha
		}
	}
	for i := range x.Relations {
		if x.Relations[i].From == "" || x.Relations[i].Predicate == "" || x.Relations[i].To == "" {
			return errors.New("invalid extractor relation")
		}
		x.Relations[i].SourceNode = n.ID
		x.Relations[i].RunID = run
		x.Relations[i].At = now
	}
	return kg.AppendBatch(x.Entities, x.Relations)
}

func ensureGraphBranch(root string, continueMode bool) error {
	out, err := exec.Command("git", "-C", root, "branch", "--show-current").Output()
	if err != nil {
		return errors.New("dev-loop graph requires a git repository")
	}
	branch := strings.TrimSpace(string(out))
	if continueMode {
		if !strings.HasPrefix(branch, "devloop/") {
			return fmt.Errorf("--continue requires a devloop/* branch, currently %q", branch)
		}
		return nil
	}
	base := "devloop/" + time.Now().UTC().Format("20060102-150405")
	for i := 0; i < 5; i++ {
		name := base
		if i > 0 {
			// Branch-name collision within the same second: retry with a
			// unique nanosecond suffix.
			name = fmt.Sprintf("%s-%d", base, time.Now().UnixNano())
		}
		out, err := exec.Command("git", "-C", root, "checkout", "-b", name).CombinedOutput()
		if err == nil {
			return nil
		}
		if !strings.Contains(string(out), "already exists") {
			return fmt.Errorf("create graph branch: %s", out)
		}
	}
	return errors.New("create graph branch: repeated branch-name collisions")
}

type nodeResult struct {
	node        *graph.Node
	entry       graph.Entry
	patch, diff string
	err         error
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		b, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		return os.WriteFile(target, b, info.Mode())
	})
}
func runNode(ctx context.Context, root string, c config, n *graph.Node, kb *graph.KB, kg *graph.Knowledge) (res nodeResult) {
	res.node = n
	workspace, e := os.MkdirTemp("", "dev-loop-node-")
	if e != nil {
		res.err = e
		return
	}
	defer os.RemoveAll(workspace)
	if out, err := exec.Command("git", "-C", root, "worktree", "add", "--detach", workspace, "HEAD").CombinedOutput(); err != nil {
		res.err = fmt.Errorf("create node worktree: %s", out)
		return
	}
	defer exec.Command("git", "-C", root, "worktree", "remove", "--force", workspace).Run()
	if e = copyTree(filepath.Join(root, ".devloop"), filepath.Join(workspace, ".devloop")); e != nil {
		res.err = e
		return
	}
	p, e := graph.BuildPrompt(workspace, n, kb, kg, c.Include)
	if e != nil {
		res.err = e
		return
	}
	out, e := shell(ctx, workspace, command(c, "AGENT_CMD_"+strings.ToUpper(n.Agent)), p)
	if e != nil {
		res.err = e
		return
	}
	gate, e := shell(ctx, workspace, "bash .devloop/gate.sh", "")
	if e != nil {
		res.err = fmt.Errorf("gate failed: %s", gate)
		return
	}
	if out, err := exec.Command("git", "-C", workspace, "add", "-N", "--all", "--", ".", ":(exclude).devloop").CombinedOutput(); err != nil {
		res.err = fmt.Errorf("discover node changes: %s", out)
		return
	}
	diffBytes, err := exec.Command("git", "-C", workspace, "diff", "--binary", "HEAD", "--", ".", ":(exclude).devloop").CombinedOutput()
	if err != nil {
		res.err = fmt.Errorf("capture node diff failed: %s", diffBytes)
		return
	}
	res.patch = string(diffBytes)
	statBytes, err := exec.Command("git", "-C", workspace, "diff", "--name-only", "HEAD", "--", ".", ":(exclude).devloop").CombinedOutput()
	if err != nil {
		res.err = fmt.Errorf("list changed files failed: %s", statBytes)
		return
	}
	changed := strings.Fields(string(statBytes))
	res.diff = res.patch
	reviewPrompt := fmt.Sprintf("Review graph node %s. Reply Status: PASS or Status: FAIL.\nScope:\n%s\nVerify:\n- %s\nAgent output:\n%s\nGate:\n%s\nExact diff:\n%s", n.ID, n.Scope, strings.Join(n.Verify, "\n- "), out, gate, res.diff)
	review, e := shell(ctx, workspace, command(c, "CHECKER_CMD"), reviewPrompt)
	if e != nil || !strings.Contains(review, "Status: PASS") {
		res.err = fmt.Errorf("review failed: %s", review)
		return
	}
	res.entry = graph.Entry{NodeID: n.ID, Status: "pass", OutputSummary: outputSummary(out), FilesChanged: changed, VerifyResult: "pass"}
	return
}

// integrate persists the reviewed patch, flips the node to the persisted
// integrating state, and applies the patch to the index. Persisting before
// mutating closes the crash window between git apply and kb.Complete: on
// --continue such nodes are finished from the saved patch instead of being
// re-dispatched.
func integrate(root string, kb *graph.KB, res nodeResult) error {
	if res.patch == "" {
		return nil
	}
	dir := filepath.Join(root, ".devloop", "kb")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, res.node.ID+".patch"), []byte(res.patch), 0644); err != nil {
		return err
	}
	files, err := json.Marshal(res.entry.FilesChanged)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, res.node.ID+".files.json"), files, 0644); err != nil {
		return err
	}
	if err := kb.SetStatus(res.node.ID, graph.Integrating); err != nil {
		return err
	}
	cmd := exec.Command("git", "-C", root, "apply", "--index", "-")
	cmd.Stdin = strings.NewReader(res.patch)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("integrate node %s: %s", res.node.ID, out)
	}
	return nil
}
func clearSavedPatch(root, id string) {
	dir := filepath.Join(root, ".devloop", "kb")
	_ = os.Remove(filepath.Join(dir, id+".patch"))
	_ = os.Remove(filepath.Join(dir, id+".files.json"))
}
func sameFiles(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range b {
		m[x] = true
	}
	for _, x := range a {
		if !m[x] {
			return false
		}
	}
	return true
}

// resumeIntegrating finishes a node that crashed between persisting its
// reviewed patch and completing its kb entry. It verifies the staged diff
// against the saved patch (or re-applies the saved patch when the crash hit
// before git apply), then completes the node instead of re-dispatching it.
func resumeIntegrating(root string, n *graph.Node, kb *graph.KB, plan string) (graph.Status, error) {
	dir := filepath.Join(root, ".devloop", "kb")
	patch, err := os.ReadFile(filepath.Join(dir, n.ID+".patch"))
	if err != nil {
		// No persisted patch: nothing to finish, re-dispatch as pending.
		if err := kb.SetStatus(n.ID, graph.Pending); err != nil {
			return graph.Pending, err
		}
		return graph.Pending, nil
	}
	files := []string{}
	if b, err := os.ReadFile(filepath.Join(dir, n.ID+".files.json")); err == nil {
		if err := json.Unmarshal(b, &files); err != nil {
			return graph.Pending, fmt.Errorf("corrupt saved file list for node %s: %w", n.ID, err)
		}
	} else {
		// Crash between patch and file list: derive the list from the patch.
		for _, line := range strings.Split(string(patch), "\n") {
			if p, ok := strings.CutPrefix(line, "+++ b/"); ok {
				files = append(files, p)
			}
		}
	}
	stagedBytes, err := exec.Command("git", "-C", root, "diff", "--cached", "--binary").Output()
	if err != nil {
		return graph.Pending, fmt.Errorf("inspect staged changes for node %s: %w", n.ID, err)
	}
	stagedOut, _ := exec.Command("git", "-C", root, "diff", "--cached", "--name-only").Output()
	stagedList := strings.Fields(string(stagedOut))
	verified := bytes.Equal(stagedBytes, patch) || (len(stagedBytes) > 0 && sameFiles(stagedList, files))
	if !verified {
		if len(stagedBytes) > 0 {
			return graph.Pending, fmt.Errorf("cannot resume node %s: staged changes do not match the saved patch", n.ID)
		}
		// Crash happened before git apply: apply the reviewed patch now.
		cmd := exec.Command("git", "-C", root, "apply", "--index", "-")
		cmd.Stdin = bytes.NewReader(patch)
		if out, err := cmd.CombinedOutput(); err != nil {
			// Patch no longer applies (e.g. a sibling committed first):
			// reset and let the node re-run fresh.
			if err := kb.SetStatus(n.ID, graph.Pending); err != nil {
				return graph.Pending, err
			}
			return graph.Pending, fmt.Errorf("re-apply saved patch for node %s failed (%s); re-dispatching", n.ID, strings.TrimSpace(string(out)))
		}
	}
	entry := graph.Entry{NodeID: n.ID, Status: "pass", OutputSummary: "resumed after crash", FilesChanged: files, VerifyResult: "pass"}
	if err := kb.Complete(n, entry); err != nil {
		return graph.Pending, err
	}
	if !n.Synthetic {
		if err := markDone(plan, n.ID); err != nil {
			return graph.Pending, err
		}
	}
	if err := appendState(root, "GRAPH PASS "+n.ID, entry.OutputSummary); err != nil {
		return graph.Pending, err
	}
	clearSavedPatch(root, n.ID)
	// Commit the staged patch exactly like the live path would have.
	if out, err := exec.Command("git", "-C", root, "diff", "--cached", "--quiet").CombinedOutput(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return graph.Pending, fmt.Errorf("check staged state for node %s: %s", n.ID, out)
		}
		if out, err := exec.Command("git", "-C", root, "commit", "-m", fmt.Sprintf("feat: [%s] %s", n.ID, n.Scope)).CombinedOutput(); err != nil {
			return graph.Pending, fmt.Errorf("commit resumed node %s: %s", n.ID, out)
		}
	}
	return graph.Done, nil
}

func graphRun(root, plan string, continueMode bool) error {
	if err := ensureGraphBranch(root, continueMode); err != nil {
		return err
	}
	if plan == "" {
		plan = filepath.Join(root, ".devloop", "GRAPH.md")
	}
	absPlan, e := filepath.Abs(plan)
	if e != nil {
		return e
	}
	plan = absPlan
	planBytes, e := os.ReadFile(plan)
	if e != nil {
		return e
	}
	normalized := strings.ReplaceAll(string(planBytes), "- [x] ", "- [ ] ")
	sum := sha256.Sum256([]byte(normalized))
	planHash := fmt.Sprintf("%x", sum[:])
	f, e := os.Open(plan)
	if e != nil {
		return e
	}
	g, e := graph.Parse(f)
	f.Close()
	if e != nil {
		return e
	}
	c := loadConfig(root, g.Commands)
	graph.Layer(g, c.Batch)
	kb := graph.NewKB(filepath.Join(root, ".devloop", "kb"))
	var idx graph.Index
	if continueMode {
		idx, e = kb.Resume(g, planHash, plan)
		if e != nil {
			return e
		}
	} else {
		if e = kb.InitPlan(g, planHash, plan); e != nil {
			return e
		}
		idx, e = kb.Load()
		if e != nil {
			return e
		}
	}
	kg := graph.NewKnowledge(filepath.Join(root, ".devloop", "knowledge"), root)
	status := map[string]graph.Status{}
	for id, n := range idx.Nodes {
		status[id] = n.Status
	}
	attempts := map[string]int{}
	started := time.Now()
	iter := 0
	running := map[string]*graph.Node{}
	// Buffered so sibling goroutines never block when the main loop returns
	// early, and the deferred cancel+drain below so early returns do not leak
	// agent processes or node worktrees.
	results := make(chan nodeResult, 1024)
	runCtx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		for len(running) > 0 {
			res := <-results
			delete(running, res.node.ID)
		}
	}()
	escalated := false
	warned := map[string]bool{}
	if continueMode {
		for id, v := range idx.Nodes {
			if v.Status != graph.Integrating {
				continue
			}
			node := g.ByID(id)
			if node == nil {
				return fmt.Errorf("cannot continue: index node %s missing from plan", id)
			}
			final, err := resumeIntegrating(root, node, kb, plan)
			if err != nil {
				return err
			}
			status[id] = final
		}
	}
	for {
		runNodes := []*graph.Node{}
		for _, n := range running {
			runNodes = append(runNodes, n)
		}
		capacity := c.Max - len(running)
		if c.Max == 0 {
			capacity = 0
		}
		ready := []*graph.Node{}
		blocked := map[string]string{}
		if c.Max == 0 || capacity > 0 {
			ready, blocked = graph.Ready(g, status, runNodes, capacity)
		}
		if escalated {
			ready = nil
		}
		for id, dep := range blocked {
			if warned[id] {
				continue
			}
			warned[id] = true
			fmt.Printf("WARNING: %s blocked — %s did not complete\n", id, dep)
		}
		if len(blocked) > 0 {
			escalated = true
		}
		for _, n := range ready {
			status[n.ID] = graph.Running
			running[n.ID] = n
			if err := kb.SetStatus(n.ID, graph.Running); err != nil {
				return err
			}
			dctx, dcancel := budgetCtx(runCtx, c, started)
			go func(n *graph.Node, ctx context.Context, dcancel context.CancelFunc) {
				defer dcancel()
				results <- runNode(ctx, root, c, n, kb, kg)
			}(n, dctx, dcancel)
		}
		if len(ready) > 0 {
			iter++
		}
		if err := budgetError(c, iter, started); err != nil {
			return err
		}
		if len(running) == 0 {
			break
		}
		res := <-results
		delete(running, res.node.ID)
		if res.err == nil {
			res.err = integrate(root, kb, res)
		}
		if res.err != nil {
			clearSavedPatch(root, res.node.ID)
			attempts[res.node.ID]++
			if err := appendState(root, "GRAPH FAIL "+res.node.ID, res.err.Error()); err != nil {
				return err
			}
			if attempts[res.node.ID] >= c.Retries {
				status[res.node.ID] = graph.Escalated
				escalated = true
				fmt.Printf("WARNING: %s escalated\n", res.node.ID)
			} else {
				status[res.node.ID] = graph.Pending
			}
			if err := kb.SetStatus(res.node.ID, status[res.node.ID]); err != nil {
				return err
			}
			continue
		}
		xctx, xcancel := budgetCtx(runCtx, c, started)
		err := extract(xctx, root, c, res.node, res.entry.OutputSummary, res.diff, res.entry.FilesChanged, kg)
		xcancel()
		if err != nil {
			return fmt.Errorf("extract node %s: %w", res.node.ID, err)
		}
		if err := kb.Complete(res.node, res.entry); err != nil {
			return err
		}
		status[res.node.ID] = graph.Done
		clearSavedPatch(root, res.node.ID)
		if !res.node.Synthetic {
			if err := markDone(plan, res.node.ID); err != nil {
				return err
			}
		}
		if err := appendState(root, "GRAPH PASS "+res.node.ID, res.entry.OutputSummary); err != nil {
			return err
		}
		if res.patch != "" {
			commit := exec.Command("git", "-C", root, "commit", "-m", fmt.Sprintf("feat: [%s] %s", res.node.ID, res.node.Scope))
			if out, err := commit.CombinedOutput(); err != nil {
				return fmt.Errorf("commit node %s: %s", res.node.ID, out)
			}
		}
	}
	pending := []string{}
	for id, s := range status {
		if s != graph.Done && s != graph.Escalated {
			pending = append(pending, id)
		}
	}
	if escalated {
		return errors.New("graph stopped: one or more nodes escalated or fan-in blocked")
	}
	if len(pending) > 0 {
		return fmt.Errorf("deadlock/unresolved nodes: %s", strings.Join(pending, ", "))
	}
	return nil
}
func status(root string) error {
	kb := graph.NewKB(filepath.Join(root, ".devloop", "kb"))
	idx, e := kb.Load()
	if e != nil {
		return e
	}
	counts := map[graph.Status]int{}
	ready, blocked := 0, 0
	for _, n := range idx.Nodes {
		counts[n.Status]++
		if n.Status == graph.Pending {
			isReady := true
			for _, dep := range n.Depends {
				if idx.Nodes[dep].Status != graph.Done {
					isReady = false
					break
				}
			}
			if isReady {
				ready++
			} else {
				blocked++
			}
		}
	}
	fmt.Printf("Graph plan: %s\nGraph: %d ready, %d running, %d blocked-on-dependency, %d done, %d escalated\n", idx.PlanPath, ready, counts[graph.Running], blocked, counts[graph.Done], counts[graph.Escalated])
	return nil
}
func kgCmd(root string, args []string) error {
	kg := graph.NewKnowledge(filepath.Join(root, ".devloop", "knowledge"), root)
	if len(args) == 0 {
		return errors.New("kg requires show, query, or compact")
	}
	switch args[0] {
	case "compact":
		p, e := kg.Compact()
		if e == nil {
			fmt.Println(p)
		}
		return e
	case "show":
		es, e := kg.CurrentEntities(false)
		if e != nil {
			return e
		}
		rs, e := kg.CurrentRelations()
		if e != nil {
			return e
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"entities": es, "relations": rs})
	case "query":
		if len(args) < 2 {
			return errors.New("kg query requires id")
		}
		depth := 1
		for i := 2; i+1 < len(args); i++ {
			if args[i] == "--depth" {
				depth, _ = strconv.Atoi(args[i+1])
			}
		}
		es, err := kg.CurrentEntities(false)
		if err != nil {
			return err
		}
		rs, err := kg.CurrentRelations()
		if err != nil {
			return err
		}
		seen := map[string]bool{args[1]: true}
		front := []string{args[1]}
		selected := []graph.Relation{}
		for d := 0; d < depth; d++ {
			next := []string{}
			for _, id := range front {
				for _, r := range rs {
					if r.From == id || r.To == id {
						selected = append(selected, r)
						other := r.To
						if other == id {
							other = r.From
						}
						if !seen[other] {
							seen[other] = true
							next = append(next, other)
						}
					}
				}
			}
			front = next
		}
		picked := []graph.Entity{}
		for _, e := range es {
			if seen[e.ID] {
				picked = append(picked, e)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"entities": picked, "relations": selected})
	}
	return fmt.Errorf("unknown kg command %s", args[0])
}

// plan asks the architect to write .devloop/GRAPH.md from a task description
// plus discovered project resources, then verifies the result exists and
// parses. Agent output stays visible on stdout.
func plan(root, task string) error {
	if task == "" {
		task = "Create a dependency graph for the discovered project requirements."
	}
	c := loadConfig(root, nil)
	cmd := command(c, "AGENT_CMD_ARCHITECT")
	if cmd == "" {
		return errors.New("architect command is not configured")
	}
	resources, err := discoverResources(root)
	if err != nil {
		return err
	}
	prompt := "You are the architect. Create .devloop/GRAPH.md using the node format with Agent, Scope, Depends, Reads, Writes, Locks, and concrete verification. Model only real data dependencies.\n\nTask description:\n" + task + "\n\nProject conventions and discovered resources:\n" + resources
	x := exec.Command("sh", "-c", cmd)
	x.Dir = root
	x.Stdin = strings.NewReader(prompt)
	x.Stdout = os.Stdout
	x.Stderr = os.Stderr
	if err := x.Run(); err != nil {
		return fmt.Errorf("architect call failed: %w", err)
	}
	path := filepath.Join(root, ".devloop", "GRAPH.md")
	f, err := os.Open(path)
	if err != nil {
		return errors.New("architect did not create .devloop/GRAPH.md")
	}
	defer f.Close()
	if _, err := graph.Parse(f); err != nil {
		return fmt.Errorf("architect produced an invalid .devloop/GRAPH.md: %w", err)
	}
	return nil
}

// discoverResources collects the project conventions file and discovered
// markdown files (skipping .git and .devloop) for the architect prompt.
func discoverResources(root string) (string, error) {
	var b strings.Builder
	if data, err := os.ReadFile(filepath.Join(root, ".devloop", "AGENTS.md")); err == nil {
		b.Write(data)
		b.WriteString("\n")
	}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			if rel == ".git" || rel == ".devloop" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(info.Name(), ".md") {
			if data, err := os.ReadFile(path); err == nil {
				fmt.Fprintf(&b, "\n--- %s ---\n%s\n", rel, data)
			}
		}
		return nil
	})
	return b.String(), err
}
func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: dev-loop-graph graph|status|kg <root> ...")
		os.Exit(2)
	}
	sub := os.Args[1]
	root, _ := filepath.Abs(os.Args[2])
	var e error
	switch sub {
	case "graph":
		if len(os.Args) > 3 && os.Args[3] == "plan" {
			e = plan(root, strings.Join(os.Args[4:], " "))
		} else {
			p := ""
			cont := false
			for _, arg := range os.Args[3:] {
				if arg == "--continue" {
					cont = true
				} else if p == "" {
					p = arg
				} else {
					e = fmt.Errorf("unexpected graph argument %s", arg)
				}
			}
			if e == nil && cont {
				kg := graph.NewKnowledge(filepath.Join(root, ".devloop", "knowledge"), root)
				_, e = kg.Compact()
			}
			if e == nil {
				e = graphRun(root, p, cont)
			}
		}
	case "status":
		e = status(root)
	case "kg":
		e = kgCmd(root, os.Args[3:])
	default:
		e = fmt.Errorf("unknown command %s", sub)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", e)
		os.Exit(1)
	}
}
