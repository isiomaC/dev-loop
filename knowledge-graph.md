# dev-loop: Persistent Knowledge Graph — Design

Companion to `dev-loop-graph-mode-plan.md`. That doc covers `.devloop/kb/`:
the **execution knowledge base**, scoped to one run, keyed by node ID, used
to build dependent-node prompts. This doc covers a different thing that
feeds from it: a **persistent knowledge graph**, scoped to the project,
accumulating across every run, surviving branches and restarts.

Relationship between the two: a node's kb output is *ephemeral working
memory* for that run's dependents. Once the node passes gate + review, a
small extraction step turns that output into durable entity/relation facts
in the knowledge graph. kb answers "what does this run's fan-in node need
right now"; the knowledge graph answers "what do we know about this
codebase, period, across every run we've ever done."

## 1. Storage — flat, append-only, no DB dependency

```
.devloop/knowledge/
├── entities.jsonl      # append-only, one JSON object per line
├── relations.jsonl     # append-only, one JSON object per line
└── compacted/           # periodic folded snapshots (see §6)
    └── <timestamp>.json
```

Kept as JSONL specifically so `jq`/`grep` remain the query interface —
consistent with dev-loop's whole design choice of "no dependency beyond
bash + the CLI agents themselves." No graph DB, no server process.

**Entity line:**
```json
{"id": "routes/auth.py", "type": "file", "facts": {"has_auth_middleware": true},
 "file_sha": "a1b2c3", "source_node": "audit_routes", "run_id": "20260825-1102", "at": "2026-08-25T11:02:00Z"}
```

**Relation line:**
```json
{"from": "summarize", "predicate": "implements", "to": "CHECKLIST:1.2",
 "source_node": "summarize", "run_id": "20260825-1102", "at": "2026-08-25T11:05:00Z"}
```

## 2. Append-only, never delete

A newer fact about the same `(id, fact-key)` or `(from, predicate, to)`
doesn't overwrite — it's appended with a later timestamp. Current truth is
resolved by folding to "latest line per key" at read time:

```bash
jq -s 'group_by(.id) | map(sort_by(.at) | last)' entities.jsonl
```

Same philosophy as `gate.sh.bak`: one objective read-path resolves state,
the raw log underneath is the audit trail. A bad extraction never destroys
history — it just gets superseded by the next correct one.

## 3. Who writes, and when

Only after a node **passes gate + review** — same trust boundary as a
commit. A new lightweight role, `agents/extractor.md` +
`dispatch/extractor.md`, runs after `CHECKER_CMD` returns PASS and before
the next node's kb entry is finalized. Its job: read the node's diff +
kb output, emit entity/relation lines (files touched → entities;
"implements / depends-on / tested-by / supersedes" → relations).

This can also be folded into the existing reviewer pass instead of being a
separate agent call — the reviewer already reads the diff — controlled by
a config flag (`EXTRACTOR_MODE=separate|inline`) so teams can pick the
cheaper option without a design change later.

## 4. Staleness — the part worth being strict about

A fact like `"routes/auth.py has_auth_middleware: true"` rots the moment
someone edits that file outside dev-loop (manual commit, different branch,
different tool entirely). Every file-scoped entity fact carries `file_sha`.
Before any node's prompt pulls in an entity's facts, dev-loop checks that
hash against the file on disk right now:

- match → trust the fact, inline it
- mismatch → mark stale, do **not** inline it, optionally queue a
  re-derivation node

Everything else in the graph (relations, non-file entities like "task
CHECKLIST:1.2") can be eventually-consistent — staleness there is a lower
cost mistake than a wrong belief about current code.

## 5. Querying

`jq` covers flat lookups (by id, by predicate) and 1–2 hop traversal fine
at the scale this operates at (hundreds to low thousands of lines per
project). No graph DB.

If a workflow needs regular N-hop traversal, that's the signal to add
`dev-loop kg query <id> [--depth N]` — loads both JSONL files into memory
once, does BFS, prints the subgraph. Build this only when a real use case
needs it, not speculatively.

```
dev-loop kg query routes/auth.py           # 1-hop: direct facts + relations
dev-loop kg query routes/auth.py --depth 2 # what depends on what depends on it
dev-loop kg show                            # compacted current-state dump
```

## 6. Compaction

Append-only means the log only grows. Periodically (or on `--continue`,
or via explicit `dev-loop kg compact`):

1. Fold to latest-per-key (same jq fold as §2)
2. Drop entities whose file no longer exists in the repo
3. Write the result to `.devloop/knowledge/compacted/<timestamp>.json`
4. Leave the raw `.jsonl` logs in place (never destroyed — same instinct
   as `gate.sh.bak`, rolled forward not overwritten)

Compacted snapshots are what `dev-loop kg show` reads by default; raw logs
are the fallback / audit trail if a compacted snapshot looks wrong.

## 7. How graph-mode nodes actually use this

When `dev-loop graph` builds a node's prompt (per the execution plan), in
addition to pulling declared `Reads:` kb keys from the *current run's* kb,
it can optionally pull relevant entities from the *persistent* graph —
e.g. a node scoped to `routes/auth.py` gets that file's current
non-stale facts prepended automatically, without needing another node in
this run to have produced them. This is the payoff: cross-run memory,
not just cross-node memory within one run.

Config flag: `GRAPH_KB_INCLUDE_KNOWLEDGE=true|false` (default true), so
this can be disabled for a clean/fresh-context run.

## 8. Build order

1. `entities.jsonl` / `relations.jsonl` append + fold-read helpers (pure functions, easiest to test standalone)
2. `file_sha` staleness check on read
3. `agents/extractor.md` + `dispatch/extractor.md`, wired in after reviewer PASS
4. `dev-loop kg query` / `dev-loop kg show`
5. `dev-loop kg compact`
6. Wire persistent-graph lookups into graph-mode node prompt assembly (§7)

## 9. Testing plan

- Unit: fold-to-latest resolves correctly when the same entity has 3+ superseding lines
- Unit: stale file_sha correctly excludes a fact from prompt assembly
- Integration: extractor runs after a real reviewer PASS, produces valid entity/relation lines
- Integration: edit a file outside dev-loop between two runs, confirm the next run treats that file's facts as stale rather than inlining them
- Integration: compact a log with superseded entries, confirm the compacted snapshot matches the jq fold result exactly
