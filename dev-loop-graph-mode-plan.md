# dev-loop: Graph Execution Mode — Design & Implementation Plan

## 1. Goal

Add a `dev-loop graph` run mode that dispatches work by **real dependency
edges** instead of phase barriers, backed by a **graph knowledge base**
(`.devloop/kb/`) that gives each node exactly the context it declared it
needs — nothing more. `orchestrate` stays as-is for existing users; `graph`
is additive and, longer-term, `orchestrate` can be re-expressed as a
special case of it (see §7).

Design source: internal graph-engineering notes (loops vs. graphs, the
node/edge test, layered fan-in, false independence, silent node failure).
Every mechanism below maps to one of those failure modes.

## 2. Current state vs. gap

`orchestrate` today:
- Items belong to a **phase**; phase N+1 always waits for all of phase N.
- `**Parallel:** yes/no` allows concurrency *within* a phase only.
- Shared context is the flat, append-only `STATE.md` — every agent call
  re-reads the whole log, not just what it actually depends on.
- No consolidation/fan-in node type.
- No resource-conflict detection between "independent" items.
- No completeness check before treating a set of results as done.

Gap vs. the graph-engineering test ("does node B's prompt actually need
node A's output?"): phases are barriers, not edges. Two unrelated items in
different phases wait on each other for no reason; two items in the same
phase with a hidden shared-file conflict run concurrently for no reason.

## 3. Plan file format — `GRAPH.md`

Same item shell as `CHECKLIST.md`, new fields replacing Phase/Parallel:

```markdown
# Project Graph

## Commands (optional — overrides config.sh)
- AGENT_CMD_ARCHITECT: claude -p --model sonnet
- CHECKER_CMD: claude -p --model opus

## Nodes

- [ ] audit_routes
  **Agent:** tester
  **Scope:** List all API route files and their auth/validation status
  **Depends:** []
  **Writes:** routes.audit
  **Verify:**
  - output is valid JSON matching the audit schema

- [ ] check_auth
  **Agent:** tester
  **Scope:** Check auth middleware coverage across route files
  **Depends:** []
  **Writes:** auth.audit

- [ ] fetch_weather
  **Agent:** implementer
  **Scope:** Unrelated background task
  **Depends:** []
  **Writes:** weather.snapshot

- [ ] summarize
  **Agent:** documenter
  **Scope:** Summarize route + auth findings into one report
  **Depends:** [audit_routes, check_auth]
  **Reads:** [routes.audit, auth.audit]
  **Writes:** summary.report
  **Verify:**
  - docs/audit-report.md exists
```

**Field reference**

| Field | Required | Meaning |
|---|---|---|
| `**Depends:**` | yes | Real dependency edges only — item IDs this node needs to *have finished*. `[]` = ready immediately. |
| `**Reads:**` | no | Which kb keys get pulled into this node's prompt. Must be a subset of its dependencies' `Writes:`. Omitted = node gets no upstream context (pure parallel worker). |
| `**Writes:**` | no | kb key(s) this node's completed output is stored under. Omitted = node produces no reusable output (terminal/side-effect node). |
| `**Locks:**` | no | File/resource paths this node touches. Two *ready* nodes with intersecting locks are never dispatched concurrently, even with no `Depends:` edge between them — this is the fix for false independence (shared file/API, not shared data). |
| `**Agent:** / **Scope:** / **Verify:**` | as today | unchanged from CHECKLIST.md |

A node with zero `Depends:` and zero incoming edges from others is a fan-out
worker. A node with 2+ `Depends:` is a fan-in node.

## 4. Graph knowledge base — `.devloop/kb/`

```
.devloop/kb/
├── index.json          # manifest: every node's status + deps + writes/reads
└── <key>.json           # one file per Writes: key, e.g. routes.audit.json
```

`<key>.json` shape:
```json
{
  "node_id": "audit_routes",
  "status": "pass",
  "completed_at": "2026-08-25T11:02:00Z",
  "output_summary": "...",
  "files_changed": ["routes/auth.py", "routes/users.py"],
  "verify_result": "pass"
}
```

`index.json` shape:
```json
{
  "nodes": {
    "audit_routes": {"status": "done", "depends_on": [], "writes": ["routes.audit"]},
    "summarize":    {"status": "pending", "depends_on": ["audit_routes","check_auth"], "reads": ["routes.audit","auth.audit"]}
  }
}
```

When dev-loop builds a dependent node's prompt, it reads only the kb files
named in that node's `Reads:` list and inlines their `output_summary` +
`files_changed`. This replaces "dump all of STATE.md into every prompt"
with "dump exactly the declared upstream context." STATE.md still gets the
full run log for `status`/debugging, but it's not what agent prompts are
built from anymore in graph mode.

## 5. Execution algorithm (`dev-loop graph`)

```
1. Parse GRAPH.md → nodes[], edges (from Depends:), locks[]
2. ready = { n | all(n.depends_on) are status=done in index.json }
3. filter ready: drop any node whose Locks intersect a currently-running
   node's Locks (resource conflict → serialize, don't parallelize)
4. dispatch filtered-ready set concurrently:
     for each node:
       prompt = agents/<type>.md + dispatch/<type>.md + node.Scope
                + kb entries for node.Reads
       run AGENT_CMD_<TYPE> → gate.sh → CHECKER_CMD
       on PASS: write kb/<writes-key>.json, mark index.json done, [x] in GRAPH.md
       on FAIL: retry up to PER_TASK_MAX_RETRIES, then escalate (unchanged
                from today — escalation is still a hard stop)
5. before dispatching any fan-in node (>=2 Depends:):
     completeness check — compare len(depends_on) against count of
     status=done entries in index.json for those IDs.
     if any dependency is escalated/failed rather than done:
       do NOT dispatch the fan-in node silently on partial data.
       surface: "WARNING: <fan-in node> blocked — <dep> did not complete"
6. repeat 2–5 until ready set is empty
7. if any node remains status != done and != escalated → deadlock,
   report unresolved nodes (should only happen on a malformed GRAPH.md
   with a dependency cycle — validate for cycles at parse time, fail fast)
```

Concurrency mechanism itself (backgrounding, waiting, output capture) reuses
the existing intra-phase parallel dispatch code from `orchestrate` — this
is a scheduling change, not a new process model.

### Layered fan-in (context collapse guard)

If a node's `Depends:` list exceeds a configurable threshold (default 30),
`dev-loop graph` doesn't wait for you to have modeled batching by hand: at
parse time it auto-inserts synthetic `<node>__batch_N` summary nodes,
chunking the dependency list into groups of `BATCH_SIZE` (default 30),
each writing a `<node>.batch_N.summary` kb key. The original fan-in node's
`Reads:` is rewritten to point at the batch summaries instead of the raw
N entries. This mirrors `layered_consolidate` directly — synthesis never
happens over raw node output at scale, only over prior summaries.

## 6. New/changed CLI surface

```
dev-loop graph .                  # reads .devloop/GRAPH.md
dev-loop graph . path/to/plan.md  # custom plan file
dev-loop graph . --continue       # resume on current devloop branch
dev-loop graph plan .             # ONE architect call: task description +
                                   # discovered resources → writes GRAPH.md
                                   # (same shape as `dev-loop generate`,
                                   # decomposes into nodes/edges/batch groups)
```

`dev-loop status .` gains a graph-aware view: shows ready / running /
blocked-on-dependency / done counts instead of a flat task list when
`.devloop/GRAPH.md` is present.

New config vars (config.sh), all optional with sane defaults:

| Variable | Default | Meaning |
|---|---|---|
| `GRAPH_BATCH_SIZE` | 30 | fan-in layering threshold |
| `GRAPH_MAX_CONCURRENT` | unset (unbounded) | cap simultaneous node dispatch, e.g. for rate-limited agent APIs |
| `MAX_ITERS` / `MAX_MINUTES` / `PER_TASK_MAX_RETRIES` | same as today | unchanged, apply per-node |

## 7. Backward compatibility / migration path

`orchestrate` is left untouched in this phase — no breaking changes to
CHECKLIST.md users. Once `graph` is stable, `orchestrate` can become sugar
over it: a phase boundary is mechanically just "every item in phase N+1
`Depends:` on every item in phase N," and `**Parallel:** no` for an item
just means it additionally depends on every other item already dispatched
in its own phase. That conversion is a pure parser-level rewrite
(CHECKLIST.md → in-memory GRAPH.md-shaped structure) — worth doing later
so there's one execution engine, not two, but not required to ship graph
mode.

## 8. Build order

1. `GRAPH.md` parser + cycle validation (pure function, easiest to test standalone)
2. `.devloop/kb/` read/write layer (index.json + per-key files)
3. Ready-set computation + lock-conflict filtering
4. Dispatch loop reusing existing parallel-exec code from orchestrate.sh
5. Fan-in completeness check + blocking behavior
6. Layered batch-node auto-insertion
7. `dev-loop graph plan` (architect decomposition call)
8. `dev-loop status` graph-aware view
9. Docs + a worked example GRAPH.md (route-audit example from the design notes, ported into templates/)

## 9. Testing plan

- Unit: cycle detection on a hand-built GRAPH.md with a deliberate cycle
- Unit: ready-set computation with mixed done/pending/escalated deps
- Unit: lock-conflict filtering — two zero-Depends: nodes with overlapping Locks never co-dispatch
- Integration: the route-audit example end-to-end against a throwaway repo, confirming parallel dispatch of independent checks and single-pass fan-in
- Integration: force one dependency to escalate, confirm the fan-in node blocks with a warning instead of running on partial kb data
- Integration: synthetic 80-node fan-in, confirm batch nodes auto-insert at the configured threshold and the final consolidation only ever sees batch summaries, never raw node output
