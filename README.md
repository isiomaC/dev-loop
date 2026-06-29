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

- [Install](#install)
- [Full workflow](#full-workflow)
- [Commands](#commands)
  - [`init`](#dev-loop-init)
  - [`setup`](#dev-loop-setup)
  - [`discover`](#dev-loop-discover)
  - [`generate`](#dev-loop-generate)
  - [`verify`](#dev-loop-verify)
  - [`run`](#dev-loop-run)
  - [`orchestrate`](#dev-loop-orchestrate)
  - [`status`](#dev-loop-status)
- [Plan file format](#plan-file-format)
- [Configuring coding agents](#configuring-coding-agents)
- [The review loop](#the-review-loop)
- [Project file reference](#project-file-reference)
- [Hard stops and budgets](#hard-stops-and-budgets)
- [Design choices](#design-choices)
- [Before you trust this](#before-you-trust-this)

---

## Install

```bash
echo 'export PATH="$HOME/dev-loop/bin:$PATH"' >> ~/.zshrc
source ~/.zshrc
dev-loop          # verify: prints usage
```

## Full workflow

From an existing project with spec docs to a completed, reviewed build:

```
dev-loop init .          # scaffold .devloop/ + auto-discover .md files + gitignore

dev-loop setup .         # choose coding agents (interactive)
                         # or: dev-loop setup . --agent opencode --checker claude

dev-loop generate .      # ONE API call: architect reads source files,
                         # populates AGENTS.md, CHECKLIST.md, config.sh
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
for each tool (`claude -p`, `opencode run`, `aider --message`, etc.).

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

The architect:
1. Reads all source files listed in `AGENTS.md`
2. Rewrites `AGENTS.md` — fills tech stack, commands, directory structure
3. Rewrites `CHECKLIST.md` — removes irrelevant phases, creates project-specific items
4. Preserves existing `config.sh` if already set by `setup`; otherwise creates it
5. Backs up existing files to `.bak` before overwriting

The agent must support non-interactive file editing. Works best with
`claude -p --permission-mode acceptEdits`. With `opencode run`, the agent
reads the prompt and edits files — the generate output shows what was
modified.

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

Run again anytime to change. Also writes `config.sh.example` with all
detected agents as reference.

### Manual config

Three places, in order of precedence:
1. Plan file `## Commands` section
2. `.devloop/config.sh`
3. Built-in fallback (`claude -p --permission-mode acceptEdits`)

```bash
# .devloop/config.sh — with claude
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p --model opus"

# With opencode
AGENT_CMD="opencode run"
CHECKER_CMD="opencode run"

# With aider
AGENT_CMD="aider --yes --no-auto-commits --message"
CHECKER_CMD="aider --yes --no-auto-commits --message"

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
│   ├── SPEC.md.bak              # (auto) backup before generate overwrites
│   ├── CHECKLIST.md             # Phase-based checklist
│   ├── CHECKLIST.md.bak         # (auto) backup before generate overwrites
│   ├── AGENTS.md                # Conventions + discovered source files
│   ├── AGENTS.md.bak            # (auto) backup before generate overwrites
│   ├── LOOP.md                  # Agent protocol (linear mode)
│   ├── STATE.md                 # Append-only run log
│   ├── gate.sh                  # Test/build/lint gate (EDIT THIS)
│   ├── config.sh                # Active agent config
│   ├── config.sh.example        # Reference with all detected agents
│   ├── .escalated               # Tracks blocked/escalated tasks
│   ├── agents/                  # 7 agent persona files (editable)
│   └── dispatch/                # 7 task prompt templates
└── .gitignore                   # .devloop/ auto-appended
```

### Core files — what each one does

| File | Mode | Written by | Purpose |
|---|---|---|---|
| **SPEC.md** | `run` | You (+ `generate`) | Flat task list. Contains `- [ ]` checkboxes the loop works through. Can be an external file: `dev-loop run . my-plan.md`. |
| **CHECKLIST.md** | `orchestrate` | You (+ `generate`) | Phased task list with agent assignments, scope, verify conditions per item. |
| **AGENTS.md** | both | `init` + `discover` + `generate` | Read first by every dispatched agent. Contains tech stack, project commands, directory structure, code conventions, and the auto-discovered source file list (newest first = highest priority). `generate` fills all placeholders with real values from your source docs. |
| **LOOP.md** | `run` | `init` (editable) | Protocol instructions for the agent in linear mode. Tells it: read SPEC.md, find first unchecked task, implement only that one, write to STATE.md, never commit. |
| **STATE.md** | both | dev-loop (auto) | Append-only memory. Every iteration's maker output, gate results, checker verdict, and commit are logged here. When an agent starts iteration N, it reads STATE.md to know what happened in 1 through N-1 — so it fixes specific issues rather than starting blind. |
| **gate.sh** | both | You (critical) | The only objective pass/fail signal. Must run your real test/build/lint. If it always exits 0, the loop is just an agent agreeing with itself. |
| **config.sh** | both | `setup` (editable) | Active agent commands and budgets. Written by `setup`, sourced by every dev-loop command. `generate` preserves existing values from setup. |
| **config.sh.example** | both | `setup` (auto) | Always shows ALL detected agents with correct headless commands as reference. |

### How files feed into each mode

**Linear mode (`run`):**

```
LOOP.md   ──→ Agent prompt (protocol)
SPEC.md   ──→ Agent prompt (full task list + current task)
STATE.md  ──→ Agent prompt (memory from prior iterations)
AGENTS.md ──→ Agent reads first for tech stack/conventions
gate.sh   ──→ Runs after agent edits files
STATE.md  ←── dev-loop logs maker output, gate result, checker verdict
SPEC.md   ←── dev-loop marks task [x] on approve
```

Each iteration, the agent gets: LOOP.md + SPEC.md + current task + recent STATE.md tail. It implements ONE task, appends to STATE.md, and stops. dev-loop handles gating, reviewing, and committing.

**Orchestrate mode (`orchestrate`):**

```
AGENTS.md    ──→ Every agent reads first for project context
CHECKLIST.md ──→ Dev-loop parses items: agent type, scope, verify conditions
agents/<type>.md   ──→ Agent persona (who I am, how I work)
dispatch/<type>.md ──→ Task prompt (what to build, filled with item specifics)
                        ↓
                   Combined into one prompt → AGENT_CMD_<TYPE>
                        ↓
gate.sh      ──→ Runs after agent edits files
agents/reviewer.md     ──→ Reviewer persona
dispatch/reviewer.md   ──→ Reviewer task (diff + verify conditions)
                        ↓
                   Combined → CHECKER_CMD
                        ↓
STATE.md     ←── dev-loop logs agent output, gate, reviewer verdict, commit
CHECKLIST.md ←── dev-loop marks item [x] on reviewer PASS
```

Orchestrate does NOT use LOOP.md or SPEC.md. It uses the structured CHECKLIST.md format where each item specifies which agent to dispatch. The agent gets its persona + a task-specific dispatch prompt filled with that item's details.

### What `generate` updates

`dev-loop generate` dispatches the architect agent to read all discovered source files and rewrite:

| File | What generate does |
|---|---|
| **AGENTS.md** | Fills all `[PLACEHOLDERS]` with real values: `[PROJECT_TEST_COMMAND]` → `pnpm test`, `[Describe: language...]` → `TypeScript, Turborepo, pnpm workspaces`, fills actual directory tree from source docs |
| **CHECKLIST.md** | Removes irrelevant phases (Visual Design for a CLI tool), creates project-specific phases and items derived from the actual source documents, sets appropriate agent types |
| **config.sh** | Preserves existing values if already set by `setup`. If no config.sh exists, creates one with auto-detected agent defaults |

Backups (`.bak` files) are created before overwriting.

Verify it worked:
```bash
dev-loop verify .            # items should show [OK] not [NO SRC]
cat .devloop/AGENTS.md       # no more [PLACEHOLDERS]
diff .devloop/CHECKLIST.md .devloop/CHECKLIST.md.bak  # see what changed
```

---

## Hard stops and budgets

| Mechanism | Default | What it does |
|---|---|---|
| `MAX_ITERS` | 40 | Stop after N loop iterations |
| `MAX_MINUTES` | 120 | Stop after N minutes |
| `PER_TASK_MAX_RETRIES` | 4 | Escalate a task after N failed attempts |

Set in `config.sh` or plan file `## Commands` section.

---

## Design choices

- **Maker and checker are separate processes.** No self-grading.
- **The gate is the only objective signal.** Fix `gate.sh` before trusting the loop.
- **STATE.md is the memory.** Fresh process every iteration; state survives.
- **Escalation is a hard stop.** No skipping failed tasks.
- **No push, no merge, no force.** Stops on a branch. You open the PR.

---

## Before you trust this

- Read `gate.sh`. Auto-detect is a guess — make sure your tests actually run.
- Set `MAX_ITERS` / `MAX_MINUTES` before paid API use.
- Run `dev-loop verify .` before `orchestrate` to confirm checklist relevance.
- Read every commit before merging. A loop you don't read is technical debt.
- dev-loop never pushes or merges. It stops on a branch for human review.
