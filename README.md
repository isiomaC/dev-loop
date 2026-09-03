# dev-loop

A tool-agnostic loop that turns a written plan into reviewed, gated, committed
changes with minimal human input. Drives any CLI coding agent — `claude`,
`opencode`, `aider`, `codex` — through a spec, gates every change against real
tests, and has an independent reviewer approve or reject before committing.

dev-loop itself writes no code and makes no judgments. It is the heartbeat,
the state file, and the gate. All intelligence is delegated to whatever
`AGENT_CMD` / `CHECKER_CMD` you configure.

---

## Table of Contents

- [Prerequisites](#prerequisites)
- [Install](#install)
- [Full workflow](#full-workflow)
- [Graph mode](#graph-mode)
- [Commands](#commands)
  - [`init`](#dev-loop-init)
  - [`setup`](#dev-loop-setup)
  - [`discover`](#dev-loop-discover)
  - [`generate`](#dev-loop-generate)
  - [`verify`](#dev-loop-verify)
  - [`run`](#dev-loop-run)
  - [`orchestrate`](#dev-loop-orchestrate)
  - [`status`](#dev-loop-status)
  - [`graph`](#dev-loop-graph)
  - [`kg`](#dev-loop-kg)
- [gate.sh — the objective gate](#gatesh--the-objective-gate)
- [Plan file format](#plan-file-format)
- [Configuring coding agents](#configuring-coding-agents)
- [The review loop](#the-review-loop)
- [Project file reference](#project-file-reference)
- [Hard stops and budgets](#hard-stops-and-budgets)
- [Design choices](#design-choices)
- [Before you trust this](#before-you-trust-this)

---

## Prerequisites

dev-loop is a bash script. It calls other CLI tools. Each tool must be
**installed, on your PATH, AND authenticated** before dev-loop can use it.

### Per-agent setup

| Agent | Install | Authenticate | Verify |
|---|---|---|---|
| **Claude Code** | `npm i -g @anthropic-ai/claude-code` | `claude login` (OAuth) or `ANTHROPIC_API_KEY` | `claude -p "say hi"` |
| **opencode** | `npm i -g opencode` | `opencode auth` or set `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` | `opencode run "say hi"` |
| **aider** | `pip install aider-chat` | `OPENAI_API_KEY` or `ANTHROPIC_API_KEY` env var | `aider --message "say hi" --yes` |
| **GitHub Copilot** | Install Copilot extension | `gh auth login` + enable Copilot | Verify extension is active |
| **Cursor** | Install Cursor app | Sign in via Cursor UI | Open Cursor CLI |
| **Gemini CLI** | `npm i -g @google/gemini-cli` | `gcloud auth login` | `gemini "say hi"` |

**Common patterns:**
- Claude, opencode, aider all support `ANTHROPIC_API_KEY` environment variable
- Most tools require an active login session before headless/non-interactive mode works
- If `dev-loop setup` detects a tool but the tool errors on first run, the session likely isn't authenticated

**Verify everything works before trusting the loop:**
```bash
claude -p "say hello"                    # or opencode run "say hello"
echo $?                                  # should be 0
```

---

## Install

Clone the repository, then either run the script in place or put its `bin/`
directory on your `PATH`.

```bash
git clone https://github.com/isiomaC/dev-loop.git
cd dev-loop

# Use immediately from this checkout
./bin/dev-loop

# Or make `dev-loop` available in future zsh shells
echo "export PATH=\"$(pwd)/bin:\$PATH\"" >> ~/.zshrc
source ~/.zshrc
dev-loop          # verify: prints usage
```

The core loop is Bash. Graph mode additionally needs the engine you select:

| Engine | Requirement | Build/install behavior |
|---|---|---|
| `python` (default) | Python 3.10+; no third-party packages | Runs the bundled standard-library implementation. |
| `go` | Go toolchain (see `go.mod`) | Builds `bin/dev-loop-graph-go` automatically on first use, or run `make build`. |

Confirm the tools that apply to your chosen engine before starting a paid agent
run:

```bash
dev-loop
python3 --version                    # Python engine
go version && make build             # Go engine
```

`dev-loop` is intentionally not a packaged global installer yet: keeping the
checkout makes its templates and graph engines travel together. To update, pull
the repository and rebuild the Go binary if the graph code changed.

```bash
git pull --ff-only
make build                           # needed only when using the Go engine
```

## Full workflow

From an existing project with spec docs to a completed, reviewed build:

```
dev-loop init .          # scaffold .devloop/ + auto-discover .md files + gitignore

dev-loop setup .         # choose coding agents (interactive)
                         # or: dev-loop setup . --agent opencode --checker claude

dev-loop generate .      # ONE API call: architect reads source files,
                         # populates AGENTS.md, CHECKLIST.md, gate.sh, config.sh
                         # preserves existing config.sh choices from setup

dev-loop verify .        # FREE: check checklist items against source docs
                         # matches key terms, not exact descriptions

# edit .devloop/CHECKLIST.md if verify flagged anything

dev-loop orchestrate .   # phase-based dispatch: architect → implementer → ...
                         # each item gated, independently reviewed, committed
```

**Alternatively**, for smaller work with a flat task list:

```
dev-loop init . && dev-loop setup . && dev-loop run .
```

Or point at an external plan file anywhere:

```
dev-loop run . ~/specs/feature.md
dev-loop orchestrate . docs/build-plan.md
```

**Resume after a stop:**

```
git checkout devloop/<timestamp>
dev-loop orchestrate . --continue    # stays on current branch, picks up at first unchecked item
```

---

## Graph mode

Graph mode is for plans whose tasks have real dependencies, rather than a
single linear order. A graph node runs only after every node in `Depends` has
passed. Nodes with no unresolved dependencies may run concurrently; a shared
`Locks` value serializes nodes that would otherwise touch the same resource.

Each node gets its own isolated worktree. Its agent changes are admitted only
after the project gate passes and `CHECKER_CMD` returns `Status: PASS`. The
approved patch is then integrated and committed on a new `devloop/graph-*`
branch. This retains the normal dev-loop safety model while allowing unrelated
work to progress in parallel.

`Reads` and `Writes` are the run-scoped hand-off mechanism. A downstream node
may `Reads` only keys written by its direct dependencies; dev-loop stores those
summaries under `.devloop/kb/` and includes them in that node's prompt. This
keeps a node's context limited to declared upstream results instead of the
output of every task in the run.

### Quick start

From a Git repository you want to change:

```bash
dev-loop init .
dev-loop setup . --agent claude --checker claude

# Ask the architect to create a dependency graph from the project docs.
dev-loop graph plan . "Add an authenticated settings page"

# Review .devloop/GRAPH.md, then execute it.
dev-loop graph --engine python .
# or
dev-loop graph --engine go .

dev-loop status .
```

The command-line `--engine` choice wins over `GRAPH_ENGINE` in
`.devloop/config.sh`; omit it to use `GRAPH_ENGINE`, or the default (`python`).
Both engines use the same `GRAPH.md`, agent configuration, gate, review
contract, and `.devloop/knowledge` format. Use one engine consistently for a
given run. If a run stops, first check out the branch it created, then resume:

```bash
git checkout devloop/graph-<run-id>
dev-loop graph --engine python . --continue
```

`--continue` is deliberately restricted to a `devloop/*` branch. It resumes
saved node state rather than re-running already approved work.

### Writing a graph

`dev-loop init` creates `.devloop/GRAPH.md`. You can generate it with
`dev-loop graph plan . "your task"`, then edit it before execution. A node ID,
agent, and real dependency edges are required; `Scope` and `Verify` tell the
agent and reviewer what success means.

```markdown
# Project Graph

## Nodes

- [ ] audit_routes
  **Agent:** tester
  **Scope:** List API routes and their authentication and validation status
  **Depends:** []
  **Writes:** [routes.audit]
  **Locks:** []
  **Verify:**
  - output describes every route

- [ ] document_findings
  **Agent:** documenter
  **Scope:** Write the route audit to docs/audit-report.md
  **Depends:** [audit_routes]
  **Reads:** [routes.audit]
  **Writes:** [audit.report]
  **Locks:** [docs/audit-report.md]
  **Verify:**
  - docs/audit-report.md exists
```

Use `Depends` for actual prerequisite work, not merely a preferred ordering.
Use `Locks` for a file, migration, or other resource that cannot safely be
changed concurrently. `GRAPH_BATCH_SIZE` bounds synthetic fan-in summaries and
`GRAPH_MAX_CONCURRENT` limits simultaneous ready nodes; both belong in
`.devloop/config.sh`.

### Knowledge graph

After a node is approved, dev-loop can extract durable facts and relations into
the append-only knowledge graph at `.devloop/knowledge/entities.jsonl` and
`.devloop/knowledge/relations.jsonl`. Relevant current facts are supplied to
later graph nodes. File facts are ignored once their recorded content hash no
longer matches the file, preventing stale context from being reused.

```bash
dev-loop kg --engine python show .
dev-loop kg --engine python query routes/auth.py --depth 2 .
dev-loop kg --engine go compact .
```

`compact` creates a folded snapshot under `.devloop/knowledge/compacted/`; it
does not delete the JSONL audit trail. Set `AGENT_CMD_EXTRACTOR` to choose the
agent used for extraction and `EXTRACTOR_MODE=separate` (default) or `inline`.
The extractor must return JSON with `entities` and `relations` arrays.

---

## Commands

### `dev-loop init`

Scaffolds `.devloop/` with all config files, agent personas, and dispatch
templates. Auto-discovers existing `.md` files and populates `AGENTS.md`
with a prioritized source file list (newest first). Appends `.devloop/`
to `.gitignore`.

```
dev-loop init .
```

### `dev-loop setup`

Choose which coding agents to use. Detects installed tools (`claude`,
`opencode`, `aider`, etc.) and lets you pick maker vs reviewer. Persists
choices to config files.

```
dev-loop setup .                              # interactive menu
dev-loop setup . --agent claude --checker opencode   # non-interactive
```

Writes:
- `.devloop/config.sh` — active config sourced by every command
- `.devloop/config.sh.example` — reference showing ALL detected agents

Run again anytime to swap agents. Auto-detects the correct headless command
for each tool (`claude -p`, `opencode run`, `aider --yes --no-auto-commits --message`, etc.).

The detected tools must be **authenticated** before use (see [Prerequisites](#prerequisites)).

### `dev-loop discover`

Scans the project for `.md` files, ranks by modification time (newest =
highest priority), and updates `AGENTS.md` with a `## Source Files` table
that every dispatched agent reads.

```
dev-loop discover .                # update source file list
dev-loop discover . --checklist    # also generate CHECKLIST.md from - [ ] tasks found
```

### `dev-loop generate`

One API call. Dispatches the architect agent to read ALL discovered source
files and rewrite every template with project-specific content. Shows the
first 10 lines of the agent's response so you can verify it's working.

```
dev-loop generate .
```

The architect updates these files:

| File | What gets populated |
|---|---|
| **AGENTS.md** | Fills all `[PLACEHOLDERS]` with real values: tech stack, test/lint/build commands, directory tree from source docs |
| **CHECKLIST.md** | Removes irrelevant phases (e.g. Visual Design for a CLI tool). Creates project-specific phases and items from the actual source documents |
| **gate.sh** | Writes the correct test/lint/build commands for the project (`pnpm test` instead of `npm test`, `cargo test` for Rust, etc.). **This is the most critical file — if gate.sh is wrong, nothing passes.** |
| **config.sh** | Preserves existing values if already set by `setup`. If no config.sh exists, creates one with auto-detected agent defaults |

Backups (`.bak` files) are created before overwriting.

Verify it worked:
```bash
dev-loop verify .            # items should show [OK] not [NO SRC]
cat .devloop/AGENTS.md       # no more [PLACEHOLDERS]
bash .devloop/gate.sh        # must exit 0 for the project to work
diff .devloop/gate.sh .devloop/gate.sh.bak  # see what changed
```

### `dev-loop verify`

Free, read-only. Checks every `CHECKLIST.md` item against discovered source
files. Uses keyword matching (extracts significant terms from each item,
skips common words) so items like `` `packages/shared` `` will match
`packages/shared` in source docs regardless of formatting differences.

```
dev-loop verify .
```

```
[OK]    0.2: packages/shared — types, config schema
[OK]    1.1: packages/preview-host — HTTP server
[NO SRC] 3.1: CLI UX polish               ← too vague, no keyword match
Coverage: 26/27 items have source backing.
```

### `dev-loop run`

Linear mode: one agent implements a flat task list. Each task cycles through
maker → gate → checker → commit or retry. Uses `AGENT_CMD` for all work.

```
dev-loop run .                        # reads .devloop/SPEC.md
dev-loop run . path/to/plan.md        # reads custom plan file
dev-loop run . --continue             # resume on current devloop branch
```

Reviewer expects: `VERDICT: APPROVE` or `VERDICT: REJECT`.

### `dev-loop orchestrate`

Phase-based dispatch to specialized agents. Each item in `CHECKLIST.md` gets
routed to its assigned agent type. Parallel items within a phase run
concurrently. Reviewer gates every item before it's checked off.

```
dev-loop orchestrate .                # reads .devloop/CHECKLIST.md
dev-loop orch .                       # short alias
dev-loop orchestrate . path/to/plan.md
dev-loop orchestrate . --continue     # resume on current devloop branch
```

Progress display shows real-time item completion:
```
[2/36] 0.3: packages/create-mcp-app [implementer]
  ✓ packages/create-mcp-app  [3/36]
```

Agents: `AGENT_CMD_ARCHITECT`, `AGENT_CMD_DESIGNER`, `AGENT_CMD_IMPLEMENTER`,
`AGENT_CMD_TESTER`, `AGENT_CMD_DEPLOYER`, `AGENT_CMD_DOCUMENTER` (each falls
back to `AGENT_CMD`).

Reviewer expects: `Status: PASS` or `Status: FAIL`.

Commits use conventional types inferred from the agent: `docs:` (architect,
documenter), `design:` (designer), `feat:` (implementer), `test:` (tester),
`build:` (deployer).

### `dev-loop status`

Shows task progress and recent state log.

```
dev-loop status .
```

---

## gate.sh — the objective gate

`gate.sh` is the single most important file in `.devloop/`. It is the only
objective pass/fail signal. If it always exits 0, dev-loop is just an agent
agreeing with itself.

### How gate.sh gets populated

| Stage | What happens |
|---|---|
| `dev-loop init` | Scaffolds a generic auto-detect template that tries `npm test`, `npm run lint`, `npm run build`, `npx tsc`, `make test`, `go test`, `pytest`, `ruff` |
| `dev-loop generate` | The architect agent reads your source docs and rewrites gate.sh with the **correct project-specific commands** (e.g. `pnpm run lint` instead of `npm run lint`, `cargo test` for Rust, etc.) |
| Manual edit | You should verify and tune gate.sh after generate. It must run your real test suite and exit 0 on a clean repo |

### What gate.sh must do

- Run the project's **actual test suite** (not a stub)
- Run the project's **actual linter** (if configured)
- Run the project's **actual type checker** (if configured)
- Exit 0 on success, non-zero on failure
- Print meaningful output on failure (so the agent can read it in STATE.md)

### Example: pnpm monorepo with Turborepo

```bash
#!/usr/bin/env bash
set -euo pipefail
ran_something=0
if [ -f pnpm-workspace.yaml ]; then
  pnpm run lint 2>/dev/null    && ran_something=1
  pnpm run typecheck 2>/dev/null && ran_something=1
  pnpm run build 2>/dev/null   && ran_something=1
fi
[ "$ran_something" -eq 0 ] && echo "gate: nothing to run" >&2 && exit 1
```

### Example: Python project

```bash
#!/usr/bin/env bash
set -euo pipefail
ran_something=0
if [ -f pyproject.toml ]; then
  pytest -q 2>/dev/null  && ran_something=1
  ruff check . 2>/dev/null && ran_something=1
fi
[ "$ran_something" -eq 0 ] && echo "gate: nothing to run" >&2 && exit 1
```

### Verify gate.sh works

```bash
bash .devloop/gate.sh   # must exit 0 before trusting the loop
echo $?                  # should be 0
```

If gate.sh exits non-zero on a clean repo, **fix it before running dev-loop.**
The loop will retry every item until the gate passes, burning API credits each time.

---

## Plan file format

### SPEC.md (linear mode)

```markdown
# Spec: Add user authentication

## Goal
Users can sign up, log in, and reset their password.

## Commands (optional — overrides config.sh)
- AGENT_CMD: claude -p --permission-mode acceptEdits
- CHECKER_CMD: claude -p --model opus
- MAX_ITERS: 20

## Off-limits (optional)
- src/payments/

## Tasks
- [ ] Create User model with email, password_hash
- [ ] Add POST /api/auth/register endpoint
- [ ] Add POST /api/auth/login returning JWT
```

### CHECKLIST.md (orchestrate mode)

```markdown
# Project Checklist

## Commands (optional — overrides config.sh)
- AGENT_CMD_ARCHITECT: claude -p --model sonnet
- CHECKER_CMD: claude -p --model opus

## Phase 1: Foundation

- [ ] 1.1 Project scaffold
  **Agent:** implementer
  **Scope:** Create directory structure. Init package manager, linting, type checking.
  **Parallel:** no
  **Verify:**
  - `npm run lint` exits 0
  - `npm run typecheck` exits 0

- [ ] 1.2 Architecture docs
  **Agent:** architect
  **Scope:** ADRs, API contracts, data model. Write to docs/architecture/.
  **Parallel:** no
  **Verify:**
  - All docs exist at specified paths
```

**Item fields:**

| Field | Required | Description |
|---|---|---|
| `- [ ] N.N description` | Yes | Task and description |
| `**Agent:** type` | Yes (orch) | architect / designer / implementer / tester / deployer / documenter |
| `**Scope:** text` | No | What the item covers (fed to agent prompt) |
| `**Parallel:** yes/no` | No | Run concurrently with other parallel items in same phase |
| `**Verify:**` block | No | Verification conditions for the reviewer |

---

## Configuring coding agents

### Prerequisites

Each agent must be **installed AND authenticated** before use. See the
[Prerequisites](#prerequisites) section for per-agent setup instructions.

### `dev-loop setup` (recommended)

```
dev-loop setup .
```

Detects installed agents with correct headless commands, prompts you to choose:

```
Detected coding agents:
  1. claude -p --permission-mode acceptEdits
  2. opencode run

Maker (AGENT_CMD): which agent writes code? [1]
Reviewer (CHECKER_CMD): which agent reviews? [1]
```

Or non-interactive: `dev-loop setup . --agent opencode --checker claude`

### Headless command reference

dev-loop needs **non-interactive, headless** commands that accept a prompt
and edit files in the current directory:

| Agent | Headless command | Auth required |
|---|---|---|
| **Claude Code** | `claude -p --permission-mode acceptEdits` | `claude login` or `ANTHROPIC_API_KEY` |
| **opencode** | `opencode run` | `opencode auth` or `ANTHROPIC_API_KEY` |
| **aider** | `aider --yes --no-auto-commits --message` | `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` |
| **Gemini CLI** | `gemini -p` | `gcloud auth login` |
| **codex** | `codex -p` | OpenAI API key |
| **Custom** | Any CLI that edits files from a prompt | Tool-specific |

These are the exact command strings `dev-loop setup` configures. You can
edit `.devloop/config.sh` to change flags (add `--model opus`, etc.).

### Manual config

Three places, in order of precedence:
1. Plan file `## Commands` section
2. `.devloop/config.sh`
3. Built-in fallback (`claude -p --permission-mode acceptEdits`)

```bash
# .devloop/config.sh — with claude
AGENT_CMD="claude -p --permission-mode acceptEdits --model sonnet"
CHECKER_CMD="claude -p --model opus"

# With opencode
AGENT_CMD="opencode run"
CHECKER_CMD="opencode run"

# With aider
AGENT_CMD="aider --yes --no-auto-commits --message --model sonnet"
CHECKER_CMD="aider --yes --no-auto-commits --message --model opus"

# Mixed: opencode for code, claude for review
AGENT_CMD_IMPLEMENTER="opencode run"
CHECKER_CMD="claude -p --model opus"
```

### Full config reference

| Variable | Mode | Default |
|---|---|---|
| `AGENT_CMD` | run, orch fallback | `claude -p --permission-mode acceptEdits` |
| `CHECKER_CMD` | both | `claude -p` |
| `AGENT_CMD_ARCHITECT` | orchestrate | fallback to AGENT_CMD |
| `AGENT_CMD_DESIGNER` | orchestrate | fallback to AGENT_CMD |
| `AGENT_CMD_IMPLEMENTER` | orchestrate | fallback to AGENT_CMD |
| `AGENT_CMD_TESTER` | orchestrate | fallback to AGENT_CMD |
| `AGENT_CMD_DEPLOYER` | orchestrate | fallback to AGENT_CMD |
| `AGENT_CMD_DOCUMENTER` | orchestrate | fallback to AGENT_CMD |
| `MAX_ITERS` | both | 40 (run), 50 (orch) |
| `MAX_MINUTES` | both | 120 (run), 180 (orch) |
| `PER_TASK_MAX_RETRIES` | both | 4 |

### Graph configuration

Add these optional settings to `.devloop/config.sh` when using graph mode:

```bash
GRAPH_ENGINE=python                 # `python` (default) or `go`
GRAPH_BATCH_SIZE=30                 # maximum inputs to one fan-in summary
GRAPH_MAX_CONCURRENT=0              # 0 means no explicit concurrency cap
GRAPH_KB_INCLUDE_KNOWLEDGE=true     # include valid durable facts in prompts
EXTRACTOR_MODE=separate             # `separate` or `inline`
AGENT_CMD_EXTRACTOR="claude -p"     # used for separate knowledge extraction
```

The existing `MAX_ITERS`, `MAX_MINUTES`, `PER_TASK_MAX_RETRIES`, `AGENT_CMD`,
and `CHECKER_CMD` limits apply to graph runs too.

---

## The review loop

Every task goes through the same pipeline:

```
┌─────────┐    ┌────────┐    ┌──────────┐    ┌────────┐
│ Agent   │───→│ Gate   │───→│ Reviewer │───→│ Commit │
│ (maker) │    │ (tests)│    │ (checker)│    │ [x]    │
└─────────┘    └────────┘    └──────────┘    └────────┘
                    │              │
                    ✗ fail         ✗ reject
                    │              │
                    └── retry ─────┘
```

- **Gate** (`gate.sh`): your real test/build/lint. Exit 0 = pass.
- **Reviewer** (`CHECKER_CMD`): separate process, different from maker. Gets
  only the diff and task, not the maker's reasoning.
- **Retry**: gate fails → retry with failure context. Reviewer rejects →
  retry with specific issues. After `PER_TASK_MAX_RETRIES` → escalates.
- **Linear mode** reviewer expects `VERDICT: APPROVE` / `VERDICT: REJECT`
- **Orchestrate mode** reviewer expects `Status: PASS` / `Status: FAIL`

---

## Project file reference

```
your-project/
├── .devloop/                    # gitignored automatically
│   ├── SPEC.md                  # Linear task list
│   ├── CHECKLIST.md             # Phase-based checklist
│   ├── AGENTS.md                # Conventions + discovered source files
│   ├── LOOP.md                  # Agent protocol (linear mode)
│   ├── STATE.md                 # Append-only run log
│   ├── gate.sh                  # Test/build/lint gate (EDIT — critical)
│   ├── gate.sh.bak              # Backup before generate overwrites
│   ├── config.sh                # Active agent config
│   ├── config.sh.example        # Reference with all detected agents
│   └── .escalated               # Tracks blocked/escalated tasks
├── agents/                      # 7 agent persona files (editable)
│   ├── architect.md
│   ├── designer.md
│   ├── implementer.md
│   ├── tester.md
│   ├── deployer.md
│   ├── documenter.md
│   └── reviewer.md
└── dispatch/                    # 7 task prompt templates
    ├── architect.md
    ├── designer.md
    ├── implementer.md
    ├── tester.md
    ├── deployer.md
    ├── documenter.md
    └── reviewer.md
```

### Core files — what each one does

| File | Written by | Purpose |
|---|---|---|
| **SPEC.md** | You (+ `generate`) | Flat task list for `dev-loop run` |
| **CHECKLIST.md** | You (+ `generate`) | Phased checklist for `dev-loop orchestrate` |
| **AGENTS.md** | `init` + `discover` + `generate` | Project context every agent reads first |
| **LOOP.md** | `init` (editable) | Protocol for the agent in linear mode |
| **STATE.md** | dev-loop (auto) | Memory between iterations |
| **gate.sh** | You (`generate` helps) | **Critical.** Real test/lint commands. Exit 0 = pass. |
| **config.sh** | `setup` (editable) | Agent commands and budgets |
| **config.sh.example** | `setup` (auto) | Reference of all detected agents |

### How files feed into each mode

**Linear mode (`run`):**

```
LOOP.md   ──→ Agent prompt (protocol + task + memory)
SPEC.md   ──→ Agent prompt (full task list + current task)
STATE.md  ──→ Agent prompt (prior iteration context)
AGENTS.md ──→ Agent reads first for tech stack/conventions
gate.sh   ──→ Runs after agent; exit 0 = pass
STATE.md  ←── dev-loop logs agent output, gate, checker, commit
SPEC.md   ←── dev-loop marks task [x] on approve
```

**Orchestrate mode (`orchestrate`):**

```
AGENTS.md          ──→ Every agent reads first
CHECKLIST.md       ──→ Parsed for agent type, scope, verify conditions
agents/<type>.md   ──→ Agent persona (who I am, how I work)
dispatch/<type>.md ──→ Task prompt (what to build)
                        ↓
                   Combined → AGENT_CMD_<TYPE> → edits files
                        ↓
gate.sh            ──→ Runs after agent; exit 0 = pass
agents/reviewer.md + dispatch/reviewer.md
                        ↓
                   Combined → CHECKER_CMD → PASS or FAIL
                        ↓
STATE.md     ←── Logged automatically
CHECKLIST.md ←── Marked [x] on PASS
```

Spec and LOOP are unused in orchestrate mode.

---

## Hard stops and budgets

| Mechanism | Default | What it does |
|---|---|---|
| `MAX_ITERS` | 40 (run), 50 (orch) | Stop after N loop iterations |
| `MAX_MINUTES` | 120 (run), 180 (orch) | Stop after N minutes |
| `PER_TASK_MAX_RETRIES` | 4 | Escalate a task after N failed attempts |

Set in `config.sh` or plan file `## Commands` section.

---

## Design choices

- **Maker and checker are separate processes.** No self-grading.
- **The gate is the only objective signal.** Fix `gate.sh` before trusting.
- **STATE.md is the memory.** Fresh process every iteration; state survives.
- **Escalation is a hard stop.** No skipping failed tasks.
- **Nothing irreversible unattended.** No push, no merge. Stops on a branch.

---

## Before you trust this

- **Verify authentication first.** Run `claude -p "hi"`, `opencode run "hi"`, etc. If these error out, dev-loop will fail on every task.
- **Fix gate.sh.** Run `bash .devloop/gate.sh` — must exit 0 on a clean repo. This is the most common failure mode.
- **Set budgets.** Configure `MAX_ITERS` / `MAX_MINUTES` before paid API use.
- **Run verify first.** `dev-loop verify .` before `orchestrate` to confirm checklist relevance.
- **Read every commit.** A loop you don't read is technical debt.
