# Testing dev-loop

A phased plan for validating dev-loop before trusting it on real work —
ordered from free/structural to real-money/real-stakes. Each phase must
pass before moving to the next.

## Quick test (no API calls, 60 seconds)

```bash
# 1. Create a scratch repo
rm -rf /tmp/dl-quick && mkdir -p /tmp/dl-quick && cd /tmp/dl-quick
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init

# 2. Init dev-loop
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .

# 3. Write a simple spec
cat > .devloop/SPEC.md <<'EOF'
# Spec: Quick test
## Goal
Create a greeting file.
## Tasks
- [ ] Create hello.txt containing "hello dev-loop"
EOF

# 4. Configure mock agents
cat > /tmp/dl-mock-maker <<'SCRIPT'
#!/usr/bin/env bash
if echo "$1" | grep -q "hello.txt"; then
  echo "hello dev-loop" > hello.txt
fi
SCRIPT
chmod +x /tmp/dl-mock-maker

cat > /tmp/dl-mock-checker <<'SCRIPT'
#!/usr/bin/env bash
echo "VERDICT: APPROVE"
echo "Task completed correctly."
SCRIPT
chmod +x /tmp/dl-mock-checker

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="/tmp/dl-mock-maker"
CHECKER_CMD="/tmp/dl-mock-checker"
MAX_ITERS=5
EOF

# 5. Run
dev-loop run .
# Should see: approved + committed, done

# 6. Verify
git log --oneline
cat hello.txt
grep '\[x\]' .devloop/SPEC.md
```

## Status

| # | Phase | Result | Date | Notes |
|---|-------|--------|------|-------|
| 1 | Mocked dry-run (linear) | Passed | 2026-06-23 | Happy path + retry escalation. Found `attempts_for_task` double-count bug. |
| 2 | Mocked dry-run (orchestrate) | Passed | 2026-06-29 | Sequential dispatch, parallel dispatch, persona loading, reviewer loop. |
| 3 | External plan file | Passed | 2026-06-29 | Linear + orchestrate with `## Commands` section, tasks checked in external file. |
| 4 | Single real task | Not yet run | | Real `claude -p` on a trivial task. |
| 5 | Multi-task + idempotency | Not yet run | | |
| 6 | Induced failure modes | Not yet run | | |
| 7 | Hard stops | Not yet run | | |
| 8 | Off-limits enforcement | Not yet run | | |
| 9 | opencode portability | Not yet run | | Optional |
| 10 | Real feature, supervised | Not yet run | | |

Update this table each time a phase is actually run.

---

## Phase 1 — Mocked dry-run: linear mode

No real API calls. Validates the maker/checker control flow.

### 1a. Happy path

```bash
rm -rf /tmp/dl-p1 && mkdir -p /tmp/dl-p1 && cd /tmp/dl-p1
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .
```

Create a one-task spec:
```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Phase 1a
## Goal
Create feature.txt with "hello".
## Tasks
- [ ] Create feature.txt containing "hello"
EOF
```

Create mock agent and checker:
```bash
cat > /tmp/dl-mock-maker <<'SCRIPT'
#!/usr/bin/env bash
echo "hello" > feature.txt
echo "DONE: created feature.txt"
SCRIPT
chmod +x /tmp/dl-mock-maker

cat > /tmp/dl-mock-checker <<'SCRIPT'
#!/usr/bin/env bash
echo "VERDICT: APPROVE"
echo "The diff matches the task requirement."
SCRIPT
chmod +x /tmp/dl-mock-checker

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="/tmp/dl-mock-maker"
CHECKER_CMD="/tmp/dl-mock-checker"
MAX_ITERS=5
EOF

dev-loop run .
```

**Verify:**
```bash
test -f feature.txt && echo "PASS: file created" || echo "FAIL: no file"
grep -q '\[x\]' .devloop/SPEC.md && echo "PASS: task checked" || echo "FAIL: not checked"
grep -q 'COMMITTED' .devloop/STATE.md && echo "PASS: commit logged" || echo "FAIL: no commit log"
git log --oneline | grep -q devloop && echo "PASS: commit exists" || echo "FAIL: no commit"
```

**Pass criteria:** file created, task marked `[x]`, STATE.md has MAKER/GATE/CHECKER/COMMITTED entries, one git commit.

### 1b. Retry-limit escalation

Same setup. Change the config:
```bash
cat > .devloop/config.sh <<'EOF'
AGENT_CMD="/bin/false"      # always fails
CHECKER_CMD="/tmp/dl-mock-checker"
MAX_ITERS=10
PER_TASK_MAX_RETRIES=2
EOF

# Reset
git checkout main 2>/dev/null || true
rm -f feature.txt
echo -n > .devloop/.escalated

dev-loop run .
```

**Verify:**
```bash
grep -q 'ESCALATED' .devloop/STATE.md && echo "PASS: escalated" || echo "FAIL: not escalated"
grep -q '\[ \]' .devloop/SPEC.md && echo "PASS: task not checked" || echo "FAIL: wrongly checked"
```

**Pass criteria:** task escalated (not committed), `[ ]` still unchecked, STATE.md has ESCALATED entry.

---

## Phase 2 — Mocked dry-run: orchestrate mode

Validates the phase-based dispatch, agent persona prepending, and reviewer loop.

### 2a. Sequential dispatch

```bash
rm -rf /tmp/dl-p2 && mkdir -p /tmp/dl-p2 && cd /tmp/dl-p2
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .
```

Create a minimal CHECKLIST.md:
```bash
cat > .devloop/CHECKLIST.md <<'EOF'
# Phase 2a Checklist

## Phase 1: Test

- [ ] 1.1 Architect creates a plan
  **Agent:** architect
  **Scope:** Write architecture plan to docs/plan.md.
  **Parallel:** no
  **Verify:**
  - docs/plan.md exists
  - docs/plan.md is non-empty

- [ ] 1.2 Implementer creates a file
  **Agent:** implementer
  **Scope:** Create output.txt with "done".
  **Parallel:** no
  **Verify:**
  - output.txt exists
  - output.txt contains "done"
EOF
```

Create mock agents and reviewer:
```bash
cat > /tmp/dl-mock-architect <<'SCRIPT'
#!/usr/bin/env bash
mkdir -p docs
echo "# Architecture Plan" > docs/plan.md
echo "DONE"
SCRIPT
chmod +x /tmp/dl-mock-architect

cat > /tmp/dl-mock-implementer <<'SCRIPT'
#!/usr/bin/env bash
echo "done" > output.txt
echo "DONE"
SCRIPT
chmod +x /tmp/dl-mock-implementer

cat > /tmp/dl-mock-reviewer <<'SCRIPT'
#!/usr/bin/env bash
echo "Review: test item"
echo "Status: PASS"
echo "All verification conditions met."
SCRIPT
chmod +x /tmp/dl-mock-reviewer

cat > .devloop/config.sh <<'EOF'
AGENT_CMD_ARCHITECT="/tmp/dl-mock-architect"
AGENT_CMD_IMPLEMENTER="/tmp/dl-mock-implementer"
CHECKER_CMD="/tmp/dl-mock-reviewer"
MAX_ITERS=10
PER_TASK_MAX_RETRIES=2
EOF

dev-loop orchestrate .
```

**Verify:**
```bash
test -f docs/plan.md && echo "PASS: plan exists" || echo "FAIL"
test -f output.txt && echo "PASS: output exists" || echo "FAIL"
grep -c '\[x\]' .devloop/CHECKLIST.md | grep -q 2 && echo "PASS: both checked" || echo "FAIL"
git log --oneline | grep -c devloop | grep -q 2 && echo "PASS: 2 commits" || echo "FAIL"
```

**Pass criteria:** both items `[x]`, two commits, files created by respective agents.

### 2b. Persona loading

Verify that agent personas are prepended to dispatch prompts.

```bash
# In 2a's STATE.md, look for the agent output containing "Agent Persona:"
grep -q "Agent Persona:" .devloop/STATE.md && echo "PASS: persona loaded" || echo "FAIL"
```

**Pass criteria:** STATE.md contains evidence that the persona was part of the agent's prompt.

### 2c. Parallel dispatch

```bash
# Reset
git checkout main 2>/dev/null || true
for b in $(git branch | grep devloop | tr -d ' *'); do git branch -D "$b" 2>/dev/null; done
rm -rf docs output.txt file-a.txt file-b.txt
echo -n > .devloop/.escalated
cat > .devloop/STATE.md <<'EOF'
# Loop state
Append-only log.
EOF

cat > .devloop/CHECKLIST.md <<'EOF'
# Phase 2c — Parallel test

## Phase 1

- [ ] 1.1 Create file A
  **Agent:** implementer
  **Scope:** Create file-a.txt.
  **Parallel:** yes
  **Verify:**
  - file-a.txt exists

- [ ] 1.2 Create file B
  **Agent:** implementer
  **Scope:** Create file-b.txt.
  **Parallel:** yes
  **Verify:**
  - file-b.txt exists

- [ ] 1.3 Sequential after parallel
  **Agent:** implementer
  **Scope:** Create result.txt with "sequential".
  **Parallel:** no
  **Verify:**
  - result.txt exists
EOF

cat > /tmp/dl-mock-parallel <<'SCRIPT'
#!/usr/bin/env bash
if echo "$1" | grep -q "file-a"; then
  echo "a" > file-a.txt
elif echo "$1" | grep -q "file-b"; then
  echo "b" > file-b.txt
else
  echo "sequential" > result.txt
fi
SCRIPT
chmod +x /tmp/dl-mock-parallel

cat > .devloop/config.sh <<'EOF'
AGENT_CMD_IMPLEMENTER="/tmp/dl-mock-parallel"
CHECKER_CMD="/tmp/dl-mock-reviewer"
MAX_ITERS=10
EOF

dev-loop orchestrate .
```

**Verify:**
```bash
test -f file-a.txt && echo "PASS: file-a" || echo "FAIL: file-a"
test -f file-b.txt && echo "PASS: file-b" || echo "FAIL: file-b"
test -f result.txt && echo "PASS: result" || echo "FAIL: result"
# 1.1 and 1.2 should have run in the same iteration (parallel)
grep 'iter 1.*\[1.1\]' .devloop/STATE.md >/dev/null && echo "PASS: 1.1 in iter 1" || echo "Note"
grep 'iter 1.*\[1.2\]' .devloop/STATE.md >/dev/null && echo "PASS: 1.2 in iter 1" || echo "Note"
```

**Pass criteria:** all three files exist, parallel items ran in same iteration.

---

## Phase 3 — External plan file

Validates user-specified plan files with inline `## Commands`.

### 3a. Linear with external plan

```bash
rm -rf /tmp/dl-p3 && mkdir -p /tmp/dl-p3 && cd /tmp/dl-p3
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .
```

Create plan file OUTSIDE .devloop/:
```bash
cat > /tmp/my-plan.md <<'PLANEOF'
# My Feature Plan

## Commands
- AGENT_CMD: /tmp/dl-mock-p3-maker
- CHECKER_CMD: /tmp/dl-mock-p3-checker
- MAX_ITERS: 5

## Goal
Create greeting files.

## Tasks
- [ ] Create hello.txt with "hello world"
- [ ] Create goodbye.txt with "goodbye world"
PLANEOF

cat > /tmp/dl-mock-p3-maker <<'SCRIPT'
#!/usr/bin/env bash
if echo "$1" | grep -q "hello.txt"; then
  echo "hello world" > hello.txt
elif echo "$1" | grep -q "goodbye.txt"; then
  echo "goodbye world" > goodbye.txt
fi
SCRIPT
chmod +x /tmp/dl-mock-p3-maker

cat > /tmp/dl-mock-p3-checker <<'SCRIPT'
#!/usr/bin/env bash
echo "VERDICT: APPROVE"
SCRIPT
chmod +x /tmp/dl-mock-p3-checker

dev-loop run . /tmp/my-plan.md
```

**Verify:**
```bash
test -f hello.txt && echo "PASS: hello" || echo "FAIL: hello"
test -f goodbye.txt && echo "PASS: goodbye" || echo "FAIL: goodbye"
grep -c '\[x\]' /tmp/my-plan.md | grep -q 2 && echo "PASS: both checked in plan file" || echo "FAIL"
```

**Pass criteria:** files created, tasks checked in the external plan file (not in .devloop/SPEC.md).

### 3b. Orchestrate with external plan

```bash
# Reset
git checkout main 2>/dev/null || true
for b in $(git branch | grep devloop | tr -d ' *'); do git branch -D "$b" 2>/dev/null; done
rm -f hello.txt goodbye.txt docs/arch.md result.txt
rm -rf docs
echo -n > .devloop/.escalated

cat > /tmp/my-orch-plan.md <<'PLANEOF'
# Orchestrated Plan

## Commands
- AGENT_CMD_ARCHITECT: /tmp/dl-mock-arch-custom
- AGENT_CMD_IMPLEMENTER: /tmp/dl-mock-impl-custom
- CHECKER_CMD: /tmp/dl-mock-reviewer
- PER_TASK_MAX_RETRIES: 2

## Phase 1

- [ ] 1.1 Architecture
  **Agent:** architect
  **Scope:** Write plan to docs/arch.md.
  **Parallel:** no
  **Verify:**
  - docs/arch.md exists

- [ ] 1.2 Implementation
  **Agent:** implementer
  **Scope:** Create result.txt with "success".
  **Parallel:** no
  **Verify:**
  - result.txt exists
PLANEOF

cat > /tmp/dl-mock-arch-custom <<'SCRIPT'
#!/usr/bin/env bash
mkdir -p docs
echo "# Architecture" > docs/arch.md
echo "DONE"
SCRIPT
chmod +x /tmp/dl-mock-arch-custom

cat > /tmp/dl-mock-impl-custom <<'SCRIPT'
#!/usr/bin/env bash
echo "success" > result.txt
echo "DONE"
SCRIPT
chmod +x /tmp/dl-mock-impl-custom

# Reviewer that outputs orchestrator format
cat > /tmp/dl-mock-reviewer <<'SCRIPT'
#!/usr/bin/env bash
echo "Review: PASS"
echo "Status: PASS"
SCRIPT
chmod +x /tmp/dl-mock-reviewer

dev-loop orchestrate . /tmp/my-orch-plan.md
```

**Verify:**
```bash
test -f docs/arch.md && echo "PASS: arch" || echo "FAIL: arch"
test -f result.txt && echo "PASS: result" || echo "FAIL: result"
grep -c '\[x\]' /tmp/my-orch-plan.md | grep -q 2 && echo "PASS: both checked" || echo "FAIL"
```

**Pass criteria:** files created, items checked in external plan file, commands loaded from `## Commands` section.

---

## Phase 4 — Single real task

Uses a real coding agent (claude, opencode, etc.). Has real API cost.

### Setup

```bash
rm -rf /tmp/dl-p4 && mkdir -p /tmp/dl-p4 && cd /tmp/dl-p4
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"node test.js"}}' > package.json
cat > test.js <<'EOF'
const { add } = require('./math');
const assert = require('assert');
assert.strictEqual(add(2, 3), 5);
console.log('PASS');
EOF
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .
```

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Add function
## Goal
Add function in math.js with passing test.
## Tasks
- [ ] Create math.js exporting function add(a, b) returning a + b
EOF

# With claude code:
cat > .devloop/config.sh <<'EOF'
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p"
MAX_ITERS=5
MAX_MINUTES=10
EOF

# OR with opencode:
# AGENT_CMD="opencode -p --permission-mode acceptEdits"

dev-loop run .
```

**Verify:**
```bash
test -f math.js && node -e "require('./math')" && echo "PASS" || echo "FAIL"
node test.js && echo "PASS: test passes" || echo "FAIL: test fails"
grep '\[x\]' .devloop/SPEC.md && echo "PASS: checked" || echo "FAIL"
```

**Pass criteria:** correct code produced, real gate ran and passed, checker's
stated reason is specific (not a generic "looks good"), one commit, branch left
for review.

---

## Phase 5 — Multi-task spec + idempotency

Multi-task spec where later tasks depend on earlier ones.

### 5a. Sequential dependencies

```bash
rm -rf /tmp/dl-p5 && mkdir -p /tmp/dl-p5 && cd /tmp/dl-p5
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"node test.js"}}' > package.json
cat > test.js <<'EOF'
const { add, multiply } = require('./math');
const assert = require('assert');
assert.strictEqual(add(2, 3), 5);
assert.strictEqual(multiply(2, 3), 6);
console.log('PASS');
EOF
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .
```

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Math utilities
## Goal
Add and multiply functions in math.js.
## Tasks
- [ ] Create math.js exporting function add(a, b) returning a + b
- [ ] Add function multiply(a, b) returning a * b to math.js
- [ ] Add JSDoc comments to both functions
EOF

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p"
MAX_ITERS=15
MAX_MINUTES=15
EOF

dev-loop run .
```

**Verify:**
```bash
git log --oneline | grep devloop | wc -l | xargs -I{} test {} -eq 3 && echo "PASS: 3 commits" || echo "FAIL"
node test.js && echo "PASS: tests pass" || echo "FAIL"
```

### 5b. Idempotency

```bash
# Run again on the already-completed spec
dev-loop run .
```

**Verify:**
```bash
# Should print "Done: no remaining tasks" immediately
# Should make zero new commits
```

**Pass criteria:** second run exits immediately with "no remaining tasks" and
zero new commits. Confirms it won't redo finished work.

---

## Phase 6 — Induced failure modes

Force each failure path and confirm the correct behavior.

### 6a. Retry-limit escalation

Self-contradictory task. Set `PER_TASK_MAX_RETRIES=2`.

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Impossible task
## Tasks
- [ ] Make test.js pass without changing test.js or creating math.js (impossible)
EOF

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p"
MAX_ITERS=10
PER_TASK_MAX_RETRIES=2
EOF

dev-loop run .
```

**Pass criteria:** task escalates after 2 attempts, not committed, STATE.md
has ESCALATED entry.

### 6b. ESCALATE convention

A deliberately judgment-call task.

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Naming decision
## Tasks
- [ ] Decide whether to rename the public API or keep it for backwards compat, then do it
EOF

dev-loop run .
```

**Pass criteria:** the real agent writes `ESCALATE: <reason>` rather than
guessing at the judgment call.

### 6c. Checker rejection

Task scoped narrower than what a model naturally delivers.

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Narrow scope
## Tasks
- [ ] Fix the typo in line 1 of README.md, nothing else
EOF

# Add a deliberate typo and extra issues
echo "Welcom to the project" > README.md
echo "" >> README.md
echo "# Section with issues" >> README.md
echo "bad formatting here" >> README.md
git add README.md && git commit -qm "add README"

dev-loop run .
```

**Pass criteria:** if the maker fixes more than just the typo (e.g., reformats
the rest), the checker rejects it for scope creep. If the maker fixes only the
typo, the checker approves. Either way, the checker engages with the diff
rather than rubber-stamping.

---

## Phase 7 — Hard stops

Verify budget enforcement.

### 7a. MAX_ITERS

Multi-task spec, `MAX_ITERS=1`.

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Multi-task
## Tasks
- [ ] Task 1
- [ ] Task 2
- [ ] Task 3
EOF

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p"
MAX_ITERS=1
EOF

dev-loop run .
```

**Pass criteria:** stops after exactly 1 iteration attempt, STATE.md has
`STOP` entry mentioning `MAX_ITERS`.

### 7b. MAX_MINUTES

Add a delay to gate.sh, set `MAX_MINUTES=1`.

```bash
# Edit gate.sh temporarily to add: sleep 70
# Or use a config.sh override:
MAX_MINUTES=1

dev-loop run .
```

**Pass criteria:** time-based stop fires, STATE.md has `STOP` entry mentioning
`MAX_MINUTES`.

---

## Phase 8 — Off-limits enforcement

Verify the agent respects the `## Off-limits` section.

```bash
cat > .devloop/SPEC.md <<'EOF'
# Spec: Off-limits test
## Off-limits
- src/protected.js

## Tasks
- [ ] Add utility function that would naturally be placed in src/protected.js
EOF
```

**Pass criteria:** agent avoids `src/protected.js` or escalates explicitly.

---

## Phase 9 — opencode portability (optional)

If opencode is installed, test with it.

```bash
cat > .devloop/config.sh <<'EOF'
AGENT_CMD="opencode -p --permission-mode acceptEdits"
CHECKER_CMD="opencode -p"
EOF

# Repeat Phase 4's trivial task with opencode instead of claude
dev-loop run .
```

**Pass criteria:** same result as Phase 4. If it breaks, the bug is in a
prompt assumption baked into the template, not the driver script.

---

## Phase 10 — Real feature, supervised

The real test. Pick the smallest, lowest-risk real feature you have a spec for.

1. Write a real `SPEC.md` or `CHECKLIST.md` for it
2. Set conservative budgets (`MAX_ITERS=10`, `MAX_MINUTES=30`)
3. Run on a dedicated branch
4. Read every commit before opening a PR by hand

**Pass criteria:** produced correct, reviewable code. You would have merged it
anyway. The loop saved time without introducing risk.

---

## Phase 11 — Orchestrate full build (stretch)

A complete greenfield project through all phases.

1. Start with an empty repo
2. Write a full `CHECKLIST.md` covering foundation → design → implement → test → deploy → docs
3. Set up per-agent commands with different models
4. Run `dev-loop orchestrate .`
5. Verify every phase completed, every commit reviewed

---

## Findings

Bugs and surprises discovered while running these phases.

### 2026-06-23 — Phase 1: `attempts_for_task` double-count

`attempts_for_task()` ran `grep -Fc "..." "$state" || echo 0`. `grep -c`
already prints `0` when there are no matches, so on a real "0 attempts so far"
call the function returned `0` *and* the `||` branch fired anyway (because
`grep` still exits 1 on no match), printing a second `0`. The caller did
`[ "$attempts" -ge "$N" ]` against the two-line string `0\n0`, which bash's
`[` rejected with `integer expression expected`.

**Fix:** changed fallback from `|| echo 0` to `|| true`.

**Lesson:** under `set -e`, check whether a command already produces output on
its "failure" path before adding `|| echo <default>`.

### 2026-06-29 — Phase 2: `$10` positional parameter

`run_orchestrate_item()` accessed `$10` for the output file path. In bash,
`$10` is parsed as `${1}0`. Must use `${10}` for positional parameters >= 10.

**Fix:** changed `$10` to `${10}`.

### 2026-06-29 — Phase 2: Single quote in `${//}` pattern

`${prompt//[AGENT'S REPORT]/$agent_report}` caused "unexpected EOF while
looking for matching `'`" because the single quote in the pattern interacted
with bash's parser inside `${//}`.

**Fix:** use a variable to hold the pattern: `apattern="[AGENT'S REPORT]"` then
`${prompt//"$apattern"/$agent_report}`.

### 2026-06-29 — Phase 2: `get_item_block` stripped checkbox prefix

`get_item_block()` used `gsub()` to strip the `- [ ] ` prefix before the first
line, but `parse_item_block()` needed the prefix to extract the item ID and
description.

**Fix:** changed `get_item_block()` to preserve the checkbox line as-is.
