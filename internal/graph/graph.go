package graph

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	Pending     Status = "pending"
	Running     Status = "running"
	Integrating Status = "integrating"
	Done        Status = "done"
	Escalated   Status = "escalated"
)

type Node struct {
	ID        string   `json:"id"`
	Done      bool     `json:"done"`
	Agent     string   `json:"agent"`
	Scope     string   `json:"scope"`
	Depends   []string `json:"depends_on,omitempty"`
	Reads     []string `json:"reads,omitempty"`
	Writes    []string `json:"writes,omitempty"`
	Locks     []string `json:"locks,omitempty"`
	Verify    []string `json:"verify,omitempty"`
	Synthetic bool     `json:"synthetic,omitempty"`
}
type Graph struct {
	Nodes    []*Node           `json:"nodes"`
	Commands map[string]string `json:"commands,omitempty"`
}

func (g *Graph) ByID(id string) *Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

func list(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if s == "" {
		return nil
	}
	p := strings.Split(s, ",")
	out := make([]string, 0, len(p))
	for _, x := range p {
		x = strings.TrimSpace(x)
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}
func Parse(r io.Reader) (*Graph, error) {
	g := &Graph{Commands: map[string]string{}}
	sc := bufio.NewScanner(r)
	var n *Node
	commands := false
	verify := false
	for sc.Scan() {
		line := sc.Text()
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## ") {
			commands = strings.EqualFold(trim, "## Commands")
			verify = false
			continue
		}
		if commands && strings.HasPrefix(trim, "- ") {
			p := strings.SplitN(strings.TrimPrefix(trim, "- "), ":", 2)
			if len(p) == 2 {
				g.Commands[strings.TrimSpace(p[0])] = strings.TrimSpace(p[1])
			}
			continue
		}
		if strings.HasPrefix(line, "- [") {
			close := strings.Index(line, "] ")
			if close < 0 || strings.TrimSpace(line[close+2:]) == "" {
				return nil, fmt.Errorf("invalid node line: %s", line)
			}
			n = &Node{ID: strings.Fields(strings.TrimSpace(line[close+2:]))[0], Done: strings.HasPrefix(line, "- [x]")}
			g.Nodes = append(g.Nodes, n)
			verify = false
			continue
		}
		if n == nil {
			continue
		}
		field := func(name string) (string, bool) {
			prefix := "**" + name + ":**"
			if strings.HasPrefix(trim, prefix) {
				return strings.TrimSpace(strings.TrimPrefix(trim, prefix)), true
			}
			return "", false
		}
		if v, ok := field("Agent"); ok {
			n.Agent = v
			verify = false
		} else if v, ok := field("Scope"); ok {
			n.Scope = v
			verify = false
		} else if v, ok := field("Depends"); ok {
			n.Depends = list(v)
			verify = false
		} else if v, ok := field("Reads"); ok {
			n.Reads = list(v)
			verify = false
		} else if v, ok := field("Writes"); ok {
			n.Writes = list(v)
			verify = false
		} else if v, ok := field("Locks"); ok {
			n.Locks = list(v)
			verify = false
		} else if _, ok := field("Verify"); ok {
			verify = true
		} else if verify && strings.HasPrefix(trim, "- ") {
			n.Verify = append(n.Verify, strings.TrimSpace(strings.TrimPrefix(trim, "- ")))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		if n.ID == "" || ids[n.ID] || !safeToken(n.ID) {
			return nil, fmt.Errorf("duplicate/empty node %q", n.ID)
		}
		ids[n.ID] = true
		if n.Agent == "" && !n.Synthetic {
			return nil, fmt.Errorf("node %s missing Agent", n.ID)
		}
	}
	for _, n := range g.Nodes {
		for _, d := range n.Depends {
			if !ids[d] {
				return nil, fmt.Errorf("node %s depends on unknown node %s", n.ID, d)
			}
		}
		allowed := map[string]bool{}
		for _, d := range n.Depends {
			for _, key := range g.ByID(d).Writes {
				allowed[key] = true
			}
		}
		for _, key := range n.Reads {
			if !allowed[key] {
				return nil, fmt.Errorf("node %s Reads key %s not written by direct dependencies", n.ID, key)
			}
		}
		for _, key := range append(append([]string{}, n.Reads...), n.Writes...) {
			if !safeToken(key) {
				return nil, fmt.Errorf("node %s has unsafe kb key %s", n.ID, key)
			}
		}
	}
	if err := validateAcyclic(g); err != nil {
		return nil, err
	}
	return g, nil
}
func safeToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
func validateAcyclic(g *Graph) error {
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return fmt.Errorf("dependency cycle at %s", id)
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		for _, d := range g.ByID(id).Depends {
			if err := visit(d); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, n := range g.Nodes {
		if err := visit(n.ID); err != nil {
			return err
		}
	}
	return nil
}
func intersects(a, b []string) bool {
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if m[x] {
			return true
		}
	}
	return false
}
func Ready(g *Graph, status map[string]Status, running []*Node, max int) ([]*Node, map[string]string) {
	out := []*Node{}
	blocked := map[string]string{}
	locks := [][]string{}
	for _, n := range running {
		locks = append(locks, n.Locks)
	}
	for _, n := range g.Nodes {
		if status[n.ID] != Pending {
			continue
		}
		ok := true
		for _, d := range n.Depends {
			if status[d] == Escalated {
				blocked[n.ID] = d
				ok = false
				break
			}
			if status[d] != Done {
				ok = false
			}
		}
		if !ok {
			continue
		}
		conflict := false
		for _, l := range locks {
			if intersects(n.Locks, l) {
				conflict = true
			}
		}
		if conflict {
			continue
		}
		out = append(out, n)
		locks = append(locks, n.Locks)
		if max > 0 && len(out) >= max {
			break
		}
	}
	return out, blocked
}
func Layer(g *Graph, size int) {
	if size <= 0 {
		return
	}
	original := append([]*Node(nil), g.Nodes...)
	for _, n := range original {
		if len(n.Depends) <= size {
			continue
		}
		deps := append([]string(nil), n.Depends...)
		declared := map[string]bool{}
		for _, key := range n.Reads {
			declared[key] = true
		}
		n.Depends = nil
		n.Reads = nil
		for i := 0; i < len(deps); i += size {
			end := i + size
			if end > len(deps) {
				end = len(deps)
			}
			num := i/size + 1
			id := fmt.Sprintf("%s__batch_%d", n.ID, num)
			key := fmt.Sprintf("%s.batch_%d.summary", n.ID, num)
			reads := []string{}
			for _, d := range deps[i:end] {
				if dn := g.ByID(d); dn != nil {
					for _, key := range dn.Writes {
						if declared[key] {
							reads = append(reads, key)
						}
					}
				}
			}
			g.Nodes = append(g.Nodes, &Node{ID: id, Agent: "documenter", Scope: "Summarize upstream graph outputs for layered fan-in", Depends: deps[i:end], Reads: reads, Writes: []string{key}, Synthetic: true})
			n.Depends = append(n.Depends, id)
			n.Reads = append(n.Reads, key)
		}
	}
}

type IndexNode struct {
	Status  Status   `json:"status"`
	Depends []string `json:"depends_on,omitempty"`
	Reads   []string `json:"reads,omitempty"`
	Writes  []string `json:"writes,omitempty"`
}
type Index struct {
	Nodes    map[string]IndexNode `json:"nodes"`
	PlanHash string               `json:"plan_hash"`
	PlanPath string               `json:"plan_path"`
}
type Entry struct {
	NodeID        string   `json:"node_id"`
	Status        string   `json:"status"`
	CompletedAt   string   `json:"completed_at"`
	OutputSummary string   `json:"output_summary"`
	FilesChanged  []string `json:"files_changed"`
	VerifyResult  string   `json:"verify_result"`
}
type KB struct {
	Dir string
	mu  sync.Mutex
}

func NewKB(d string) *KB           { return &KB{Dir: d} }
func KeyPath(d, key string) string { return filepath.Join(d, key+".json") }
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func (k *KB) Init(g *Graph) error {
	return k.InitPlan(g, "", "")
}
func (k *KB) InitPlan(g *Graph, hash, path string) error {
	idx := Index{Nodes: map[string]IndexNode{}, PlanHash: hash, PlanPath: path}
	for _, n := range g.Nodes {
		s := Pending
		if n.Done && k.hasArtifacts(n) {
			s = Done
		}
		idx.Nodes[n.ID] = IndexNode{Status: s, Depends: n.Depends, Reads: n.Reads, Writes: n.Writes}
	}
	return writeJSON(filepath.Join(k.Dir, "index.json"), idx)
}

// hasArtifacts reports whether the kb holds stored outputs for every one of
// the node's declared Writes keys. A node with no declared Writes produces no
// reusable output and is considered satisfied without artifacts.
func (k *KB) hasArtifacts(n *Node) bool {
	for _, key := range n.Writes {
		if _, err := os.Stat(KeyPath(k.Dir, key)); err != nil {
			return false
		}
	}
	return true
}
func (k *KB) Resume(g *Graph, hash, path string) (Index, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	matches, _ := filepath.Glob(filepath.Join(k.Dir, "*.tmp"))
	for _, p := range matches {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return Index{}, err
		}
	}
	idx, err := k.Load()
	if err != nil {
		return idx, err
	}
	if idx.PlanHash != hash || idx.PlanPath != path {
		return idx, fmt.Errorf("cannot continue: graph plan identity changed")
	}
	if len(idx.Nodes) != len(g.Nodes) {
		return idx, fmt.Errorf("cannot continue: persisted graph shape changed")
	}
	for _, n := range g.Nodes {
		v, ok := idx.Nodes[n.ID]
		if !ok || strings.Join(v.Depends, "\x00") != strings.Join(n.Depends, "\x00") || strings.Join(v.Reads, "\x00") != strings.Join(n.Reads, "\x00") || strings.Join(v.Writes, "\x00") != strings.Join(n.Writes, "\x00") {
			return idx, fmt.Errorf("cannot continue: persisted graph shape changed at %s", n.ID)
		}
	}
	for id, v := range idx.Nodes {
		if v.Status == Running {
			v.Status = Pending
			idx.Nodes[id] = v
		}
	}
	// Pre-checked nodes persisted as done by an older run but with no kb
	// artifacts would starve their dependents; reset them so they actually
	// run. Integrating nodes are left alone: the caller finishes them from
	// their saved patch instead of re-dispatching.
	for _, n := range g.Nodes {
		if !n.Done {
			continue
		}
		v := idx.Nodes[n.ID]
		if v.Status == Done && !k.hasArtifacts(n) {
			v.Status = Pending
			idx.Nodes[n.ID] = v
		}
	}
	if err = k.Save(idx); err != nil {
		return idx, err
	}
	return idx, nil
}
func (k *KB) Load() (Index, error) {
	var x Index
	b, e := os.ReadFile(filepath.Join(k.Dir, "index.json"))
	if e != nil {
		return x, e
	}
	e = json.Unmarshal(b, &x)
	return x, e
}
func (k *KB) Save(x Index) error { return writeJSON(filepath.Join(k.Dir, "index.json"), x) }
func (k *KB) SetStatus(id string, status Status) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	idx, err := k.Load()
	if err != nil {
		return err
	}
	v, ok := idx.Nodes[id]
	if !ok {
		return fmt.Errorf("unknown index node %s", id)
	}
	v.Status = status
	idx.Nodes[id] = v
	return k.Save(idx)
}
func (k *KB) Complete(n *Node, e Entry) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if e.CompletedAt == "" {
		e.CompletedAt = time.Now().UTC().Format(time.RFC3339)
	}
	for _, key := range n.Writes {
		if err := writeJSON(KeyPath(k.Dir, key), e); err != nil {
			return err
		}
	}
	idx, err := k.Load()
	if err != nil {
		return err
	}
	v := idx.Nodes[n.ID]
	v.Status = Done
	idx.Nodes[n.ID] = v
	return k.Save(idx)
}
func (k *KB) Read(key string) (Entry, error) {
	var e Entry
	b, err := os.ReadFile(KeyPath(k.Dir, key))
	if err != nil {
		return e, err
	}
	err = json.Unmarshal(b, &e)
	return e, err
}

type Entity struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Facts      map[string]any `json:"facts"`
	FileSHA    string         `json:"file_sha,omitempty"`
	SourceNode string         `json:"source_node,omitempty"`
	RunID      string         `json:"run_id,omitempty"`
	At         string         `json:"at"`
}
type Relation struct {
	From       string `json:"from"`
	Predicate  string `json:"predicate"`
	To         string `json:"to"`
	SourceNode string `json:"source_node,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	At         string `json:"at"`
}
type Knowledge struct {
	Dir, Root string
	mu        sync.Mutex
}

func NewKnowledge(d, root string) *Knowledge { return &Knowledge{Dir: d, Root: root} }
func appendJSONL(path string, vals any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(vals)
}
func (k *Knowledge) AppendEntities(es []Entity) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.appendEntities(es)
}
func (k *Knowledge) appendEntities(es []Entity) error {
	for _, e := range es {
		if err := appendJSONL(filepath.Join(k.Dir, "entities.jsonl"), e); err != nil {
			return err
		}
	}
	return nil
}
func (k *Knowledge) AppendRelations(rs []Relation) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.appendRelations(rs)
}
func (k *Knowledge) appendRelations(rs []Relation) error {
	for _, r := range rs {
		if err := appendJSONL(filepath.Join(k.Dir, "relations.jsonl"), r); err != nil {
			return err
		}
	}
	return nil
}
func (k *Knowledge) AppendBatch(es []Entity, rs []Relation) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	var eb, rb strings.Builder
	for _, e := range es {
		b, err := json.Marshal(e)
		if err != nil {
			return err
		}
		eb.Write(b)
		eb.WriteByte('\n')
	}
	for _, r := range rs {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		rb.Write(b)
		rb.WriteByte('\n')
	}
	if err := os.MkdirAll(k.Dir, 0755); err != nil {
		return err
	}
	ep := filepath.Join(k.Dir, "entities.jsonl")
	rp := filepath.Join(k.Dir, "relations.jsonl")
	ef, err := os.OpenFile(ep, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer ef.Close()
	rf, err := os.OpenFile(rp, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer rf.Close()
	ei, _ := ef.Stat()
	ri, _ := rf.Stat()
	rollback := func() { _ = ef.Truncate(ei.Size()); _ = rf.Truncate(ri.Size()) }
	if _, err = ef.WriteString(eb.String()); err != nil {
		rollback()
		return err
	}
	if _, err = rf.WriteString(rb.String()); err != nil {
		rollback()
		return err
	}
	if err = ef.Sync(); err != nil {
		rollback()
		return err
	}
	if err = rf.Sync(); err != nil {
		rollback()
		return err
	}
	return nil
}
func FileSHA(path string) (string, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
func readLines[T any](path string) ([]T, error) {
	f, e := os.Open(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var out []T
	s := bufio.NewScanner(f)
	for s.Scan() {
		var v T
		if e = json.Unmarshal(s.Bytes(), &v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, s.Err()
}
func (k *Knowledge) CurrentEntities(includeStale bool) ([]Entity, error) {
	es, e := readLines[Entity](filepath.Join(k.Dir, "entities.jsonl"))
	if e != nil {
		return nil, e
	}
	type factVersion struct {
		entity Entity
		key    string
		value  any
	}
	latest := map[string]factVersion{}
	for _, x := range es {
		for key, value := range x.Facts {
			k2 := x.ID + "\x00" + key
			if old, ok := latest[k2]; !ok || x.At >= old.entity.At {
				latest[k2] = factVersion{entity: x, key: key, value: value}
			}
		}
	}
	grouped := map[string]Entity{}
	for _, fv := range latest {
		x := fv.entity
		if x.Type == "file" && x.FileSHA != "" && !includeStale {
			sha, e := FileSHA(filepath.Join(k.Root, x.ID))
			if e != nil || sha != x.FileSHA {
				continue
			}
		}
		groupKey := x.ID + "\x00" + x.FileSHA + "\x00" + x.SourceNode + "\x00" + x.RunID + "\x00" + x.At
		cur := grouped[groupKey]
		if cur.ID == "" {
			cur = x
			cur.Facts = map[string]any{}
		}
		cur.Facts[fv.key] = fv.value
		grouped[groupKey] = cur
	}
	out := make([]Entity, 0, len(grouped))
	for _, x := range grouped {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (k *Knowledge) CurrentRelations() ([]Relation, error) {
	rs, e := readLines[Relation](filepath.Join(k.Dir, "relations.jsonl"))
	if e != nil {
		return nil, e
	}
	m := map[string]Relation{}
	for _, r := range rs {
		key := r.From + "\x00" + r.Predicate + "\x00" + r.To
		if old, ok := m[key]; !ok || r.At >= old.At {
			m[key] = r
		}
	}
	out := make([]Relation, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].From+out[i].Predicate+out[i].To < out[j].From+out[j].Predicate+out[j].To
	})
	return out, nil
}
func (k *Knowledge) Compact() (string, error) {
	es, e := k.CurrentEntities(false)
	if e != nil {
		return "", e
	}
	rs, e := k.CurrentRelations()
	if e != nil {
		return "", e
	}
	p := filepath.Join(k.Dir, "compacted", time.Now().UTC().Format("20060102T150405.000000000Z")+".json")
	return p, writeJSON(p, map[string]any{"entities": es, "relations": rs})
}
