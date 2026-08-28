package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chuck/dev-loop/internal/graph"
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
	c := config{Batch: envInt("GRAPH_BATCH_SIZE", 30), Max: envInt("GRAPH_MAX_CONCURRENT", 0), Retries: envInt("PER_TASK_MAX_RETRIES", 4), Iters: envInt("MAX_ITERS", 40), Minutes: envInt("MAX_MINUTES", 120), Include: os.Getenv("GRAPH_KB_INCLUDE_KNOWLEDGE") != "false", Extractor: os.Getenv("EXTRACTOR_MODE"), Commands: map[string]string{}}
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
	return c
}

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
func shell(root, cmd, input string) (string, error) {
	if cmd == "" {
		return "", errors.New("agent command is not configured")
	}
	x := exec.Command("sh", "-c", cmd)
	x.Dir = root
	x.Stdin = strings.NewReader(input)
	b, e := x.CombinedOutput()
	return string(b), e
}
func filesChanged(root string) []string {
	b, _ := exec.Command("git", "-C", root, "diff", "--name-only", "HEAD").Output()
	return strings.Fields(string(b))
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
func markDone(path, id string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	s := string(b)
	old := "- [ ] " + id
	if !strings.Contains(s, old) {
		return fmt.Errorf("node %s checkbox not found", id)
	}
	s = strings.Replace(s, old, "- [x] "+id, 1)
	return os.WriteFile(path, []byte(s), 0644)
}

type extraction struct {
	Entities  []graph.Entity   `json:"entities"`
	Relations []graph.Relation `json:"relations"`
}

func extract(root string, c config, n *graph.Node, out, diff string, changed []string, kg *graph.Knowledge) error {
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
	raw, e := shell(root, cmd, prompt)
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
	newBranch := "devloop/" + time.Now().UTC().Format("20060102-150405")
	if out, err := exec.Command("git", "-C", root, "checkout", "-b", newBranch).CombinedOutput(); err != nil {
		return fmt.Errorf("create graph branch: %s", out)
	}
	return nil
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
func runNode(root string, c config, n *graph.Node, kb *graph.KB, kg *graph.Knowledge) (res nodeResult) {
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
	out, e := shell(workspace, command(c, "AGENT_CMD_"+strings.ToUpper(n.Agent)), p)
	if e != nil {
		res.err = e
		return
	}
	gate, e := shell(workspace, "bash .devloop/gate.sh", "")
	if e != nil {
		res.err = fmt.Errorf("gate failed: %s", gate)
		return
	}
	if out, err := exec.Command("git", "-C", workspace, "add", "-N", "--all", "--", ".", ":(exclude).devloop").CombinedOutput(); err != nil {
		res.err = fmt.Errorf("discover node changes: %s", out)
		return
	}
	diffBytes, _ := exec.Command("git", "-C", workspace, "diff", "--binary", "HEAD", "--", ".", ":(exclude).devloop").Output()
	res.patch = string(diffBytes)
	statBytes, _ := exec.Command("git", "-C", workspace, "diff", "--name-only", "HEAD", "--", ".", ":(exclude).devloop").Output()
	changed := strings.Fields(string(statBytes))
	res.diff = res.patch
	reviewPrompt := fmt.Sprintf("Review graph node %s. Reply Status: PASS or Status: FAIL.\nScope:\n%s\nVerify:\n- %s\nAgent output:\n%s\nGate:\n%s\nExact diff:\n%s", n.ID, n.Scope, strings.Join(n.Verify, "\n- "), out, gate, res.diff)
	review, e := shell(workspace, command(c, "CHECKER_CMD"), reviewPrompt)
	if e != nil || !strings.Contains(review, "Status: PASS") {
		res.err = fmt.Errorf("review failed: %s", review)
		return
	}
	res.entry = graph.Entry{NodeID: n.ID, Status: "pass", OutputSummary: out, FilesChanged: changed, VerifyResult: "pass"}
	return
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
	results := make(chan nodeResult)
	escalated := false
	for {
		iter++
		if err := budgetError(c, iter, started); err != nil {
			return err
		}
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
			go func(n *graph.Node) { results <- runNode(root, c, n, kb, kg) }(n)
		}
		if len(running) == 0 {
			break
		}
		res := <-results
		delete(running, res.node.ID)
		if res.err != nil {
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
		if res.patch != "" {
			cmd := exec.Command("git", "-C", root, "apply", "--index", "-")
			cmd.Stdin = strings.NewReader(res.patch)
			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("integrate node %s: %s", res.node.ID, out)
			}
		}
		if err := extract(root, c, res.node, res.entry.OutputSummary, res.diff, res.entry.FilesChanged, kg); err != nil {
			return fmt.Errorf("extract node %s: %w", res.node.ID, err)
		}
		if err := kb.Complete(res.node, res.entry); err != nil {
			return err
		}
		status[res.node.ID] = graph.Done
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
func plan(root string) error {
	c := loadConfig(root, nil)
	cmd := command(c, "AGENT_CMD_ARCHITECT")
	prompt := "Create .devloop/GRAPH.md from project resources. Use nodes with Agent, Scope, Depends, Reads, Writes, Locks, Verify. Do not implement code."
	_, e := shell(root, cmd, prompt)
	return e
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
			e = plan(root)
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
