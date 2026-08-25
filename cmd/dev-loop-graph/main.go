package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	for k, v := range cmds {
		c.Commands[k] = v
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
func appendState(root, title, body string) {
	p := filepath.Join(root, ".devloop", "STATE.md")
	f, _ := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if f != nil {
		defer f.Close()
		fmt.Fprintf(f, "\n## %s\n\n%s\n", title, body)
	}
}
func markDone(path, id string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	s := string(b)
	old := "- [ ] " + id
	s = strings.Replace(s, old, "- [x] "+id, 1)
	return os.WriteFile(path, []byte(s), 0644)
}

type extraction struct {
	Entities  []graph.Entity   `json:"entities"`
	Relations []graph.Relation `json:"relations"`
}

func extract(root string, c config, n *graph.Node, out string, kg *graph.Knowledge) {
	if c.Extractor == "inline" {
		now := time.Now().UTC().Format(time.RFC3339)
		run := time.Now().UTC().Format("20060102-1504")
		entities := []graph.Entity{}
		for _, path := range filesChanged(root) {
			sha, err := graph.FileSHA(filepath.Join(root, path))
			if err == nil {
				entities = append(entities, graph.Entity{ID: path, Type: "file", Facts: map[string]any{"reviewed_by_dev_loop": true}, FileSHA: sha, SourceNode: n.ID, RunID: run, At: now})
			}
		}
		_ = kg.AppendEntities(entities)
		return
	}
	cmd := command(c, "AGENT_CMD_EXTRACTOR")
	if cmd == "" {
		return
	}
	prompt := "Emit JSON only: {\"entities\":[],\"relations\":[]}. Extract durable facts from passed graph node. Include file_sha for file entities when supplied.\nNode: " + n.ID + "\nOutput:\n" + out
	raw, e := shell(root, cmd, prompt)
	if e != nil {
		return
	}
	var x extraction
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &x) != nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	run := time.Now().UTC().Format("20060102-1504")
	for i := range x.Entities {
		x.Entities[i].SourceNode = n.ID
		x.Entities[i].RunID = run
		if x.Entities[i].At == "" {
			x.Entities[i].At = now
		}
		if x.Entities[i].Type == "file" && x.Entities[i].FileSHA == "" {
			x.Entities[i].FileSHA, _ = graph.FileSHA(filepath.Join(root, x.Entities[i].ID))
		}
	}
	for i := range x.Relations {
		x.Relations[i].SourceNode = n.ID
		x.Relations[i].RunID = run
		if x.Relations[i].At == "" {
			x.Relations[i].At = now
		}
	}
	_ = kg.AppendEntities(x.Entities)
	_ = kg.AppendRelations(x.Relations)
}
func runNode(root string, c config, n *graph.Node, kb *graph.KB, kg *graph.Knowledge) (graph.Entry, error) {
	p, e := graph.BuildPrompt(root, n, kb, kg, c.Include)
	if e != nil {
		return graph.Entry{}, e
	}
	out, e := shell(root, command(c, "AGENT_CMD_"+strings.ToUpper(n.Agent)), p)
	if e != nil {
		return graph.Entry{}, e
	}
	gate, e := shell(root, "bash .devloop/gate.sh", "")
	if e != nil {
		return graph.Entry{}, fmt.Errorf("gate failed: %s", gate)
	}
	review, e := shell(root, command(c, "CHECKER_CMD"), "Review graph node "+n.ID+". Reply Status: PASS or Status: FAIL.\nOutput:\n"+out+"\nGate:\n"+gate)
	if e != nil || !strings.Contains(review, "Status: PASS") {
		return graph.Entry{}, fmt.Errorf("review failed: %s", review)
	}
	changed := filesChanged(root)
	entry := graph.Entry{NodeID: n.ID, Status: "pass", OutputSummary: out, FilesChanged: changed, VerifyResult: "pass"}
	extract(root, c, n, out, kg)
	return entry, nil
}
func graphRun(root, plan string) error {
	if plan == "" {
		plan = filepath.Join(root, ".devloop", "GRAPH.md")
	}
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
	if e = kb.Init(g); e != nil {
		return e
	}
	kg := graph.NewKnowledge(filepath.Join(root, ".devloop", "knowledge"), root)
	status := map[string]graph.Status{}
	for _, n := range g.Nodes {
		if n.Done {
			status[n.ID] = graph.Done
		} else {
			status[n.ID] = graph.Pending
		}
	}
	attempts := map[string]int{}
	started := time.Now()
	iter := 0
	for {
		iter++
		if err := budgetError(c, iter, started); err != nil {
			return err
		}
		ready, blocked := graph.Ready(g, status, nil, c.Max)
		for id, dep := range blocked {
			fmt.Printf("WARNING: %s blocked — %s did not complete\n", id, dep)
		}
		if len(ready) == 0 {
			break
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, n := range ready {
			n := n
			status[n.ID] = graph.Running
			wg.Add(1)
			go func() {
				defer wg.Done()
				entry, err := runNode(root, c, n, kb, kg)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					attempts[n.ID]++
					appendState(root, "GRAPH FAIL "+n.ID, err.Error())
					if attempts[n.ID] >= c.Retries {
						status[n.ID] = graph.Escalated
						fmt.Printf("WARNING: %s escalated\n", n.ID)
					} else {
						status[n.ID] = graph.Pending
					}
					return
				}
				if err = kb.Complete(n, entry); err != nil {
					status[n.ID] = graph.Escalated
					return
				}
				status[n.ID] = graph.Done
				if !n.Synthetic {
					_ = markDone(plan, n.ID)
				}
				appendState(root, "GRAPH PASS "+n.ID, entry.OutputSummary)
			}()
		}
		wg.Wait()
	}
	pending := []string{}
	for id, s := range status {
		if s != graph.Done && s != graph.Escalated {
			pending = append(pending, id)
		}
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
	fmt.Printf("Graph: %d ready, %d running, %d blocked-on-dependency, %d done, %d escalated\n", ready, counts[graph.Running], blocked, counts[graph.Done], counts[graph.Escalated])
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
		es, _ := kg.CurrentEntities(false)
		rs, _ := kg.CurrentRelations()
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
			if len(os.Args) > 3 && os.Args[3] == "--continue" {
				kg := graph.NewKnowledge(filepath.Join(root, ".devloop", "knowledge"), root)
				_, _ = kg.Compact()
			} else if len(os.Args) > 3 {
				p = os.Args[3]
			}
			e = graphRun(root, p)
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
