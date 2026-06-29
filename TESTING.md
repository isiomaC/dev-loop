# Testing dev-loop

A phased plan for validating dev-loop before trusting it on real work —
ordered from free/structural to real-money/real-stakes. Each phase must
pass before moving to the next.

## Quick test (no API calls, 60 seconds)

```bash
rm -rf /tmp/dl-quick && mkdir -p /tmp/dl-quick && cd /tmp/dl-quick
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init

export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .

cat > .devloop/SPEC.md <<'EOF'
# Spec: Quick test
## Tasks
- [ ] Create hello.txt containing "hello dev-loop"
EOF

cat > /tmp/dl-mock-maker <<'SCRIPT'
#!/usr/bin/env bash
echo "hello dev-loop" > hello.txt
SCRIPT
chmod +x /tmp/dl-mock-maker

cat > /tmp/dl-mock-checker <<'SCRIPT'
#!/usr/bin/env bash
echo "VERDICT: APPROVE"
SCRIPT
chmod +x /tmp/dl-mock-checker

cat > .devloop/config.sh <<'EOF'
AGENT_CMD="/tmp/dl-mock-maker"
CHECKER_CMD="/tmp/dl-mock-checker"
MAX_ITERS=5
EOF

dev-loop run .
git log --oneline
cat hello.txt
grep '\[x\]' .devloop/SPEC.md
```

## Status

| # | Phase | Result | Date | Notes |
|---|-------|--------|------|-------|
| 1 | Mocked dry-run (linear) | Passed | 2026-06-23 | Happy path + retry escalation. Found `attempts_for_task` double-count bug. |
| 2 | Mocked dry-run (orchestrate) | Passed | 2026-06-29 | Sequential, parallel, persona loading, reviewer loop. Found `$10`, quote, and checkbox bugs. |
| 3 | External plan file | Passed | 2026-06-29 | Linear + orchestrate with `## Commands`, tasks checked in external file. |
| 4 | Single real task | Not yet run | | Trivial task with real `claude -p` or `opencode run`. |
| 5 | Multi-task + idempotency | Not yet run | | |
| 6 | Induced failure modes | Not yet run | | |
| 7 | Hard stops | Not yet run | | |
| 8 | Off-limits enforcement | Not yet run | | |
| 9 | opencode portability | In progress | 2026-06-29 | Running mcp-studio via opencode. Gate+reviewer+commit loop works. |
| 10 | Real feature, supervised | Not yet run | | |
| 11 | Orchestrate full build | In progress | 2026-06-29 | mcp-studio: 36 items, 5+ completed. See notes below. |

### mcp-studio test notes (Phase 11 in progress)

- `dev-loop init` + `discover` found 5 source files (plan.md, tech-spec.md, CONTEXT.md, 2 ADRs)
- `dev-loop setup --agent opencode --checker opencode` configured opencode for both roles
- `dev-loop generate` dispatched architect via opencode — populated AGENTS.md, CHECKLIST.md (36 items), gate.sh, config.sh
- `dev-loop verify` showed 26/27 items with source backing
- `dev-loop orchestrate` dispatched items through implementer agent
- **gate.sh bug**: `set -e` + `[ "$ran_something" -eq 0 ]` as last line caused exit 1 even when all checks passed. Fixed by adding `exit 0`.
- **reviewer empty output**: `opencode run` with large prompt as CLI arg produced no output. Fixed by piping via stdin.
- **no-changes = done**: items already implemented by prior runs produced empty diffs, causing reviewer rejection. Fixed by skipping gate+review when diff is empty.
- **escalated loop**: `continue` for escalated items went to while-loop top, finding same item again. Fixed with inner scan that skips escalated before counting iterations.
- **dots in item IDs**: `.` treated as regex wildcard in escalated grep. Fixed by escaping dots.

---

## Phase 1 — Mocked dry-run: linear mode

### 1a. Happy path

```bash
rm -rf /tmp/dl-p1 && mkdir -p /tmp/dl-p1 && cd /tmp/dl-p1
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .

cat > .devloop/SPEC.md <<'EOF'
# Spec: Phase 1a
## Tasks
- [ ] Create feature.txt containing "hello"
EOF

cat > /tmp/dl-mock-maker <<'SCRIPT'
#!/usr/bin/env bash
echo "hello" > feature.txt
SCRIPT
chmod +x /tmp/dl-mock-maker

cat > /tmp/dl-mock-checker <<'SCRIPT'
#!/usr/bin/env bash
echo "VERDICT: APPROVE"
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
test -f feature.txt && echo "PASS: file created" || echo "FAIL"
grep -q '\[x\]' .devloop/SPEC.md && echo "PASS: checked" || echo "FAIL"
grep -q 'COMMITTED' .devloop/STATE.md && echo "PASS: logged" || echo "FAIL"
```

### 1b. Retry-limit escalation

```bash
cat > .devloop/config.sh <<'EOF'
AGENT_CMD="/bin/false"
CHECKER_CMD="/tmp/dl-mock-checker"
MAX_ITERS=10
PER_TASK_MAX_RETRIES=2
EOF

git checkout main 2>/dev/null || true
rm -f feature.txt
echo -n > .devloop/.escalated

dev-loop run .
```

**Verify:**
```bash
grep -q 'ESCALATED' .devloop/STATE.md && echo "PASS: escalated" || echo "FAIL"
grep -q '\[ \]' .devloop/SPEC.md && echo "PASS: not checked" || echo "FAIL"
```

---

## Phase 2 — Mocked dry-run: orchestrate mode

### 2a. Sequential dispatch

```bash
rm -rf /tmp/dl-p2 && mkdir -p /tmp/dl-p2 && cd /tmp/dl-p2
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .

cat > .devloop/CHECKLIST.md <<'EOF'
## Phase 1: Test
- [ ] 1.1 Architect creates a plan
  **Agent:** architect
  **Scope:** Write architecture plan to docs/plan.md.
  **Parallel:** no
  **Verify:**
  - docs/plan.md exists
- [ ] 1.2 Implementer creates a file
  **Agent:** implementer
  **Scope:** Create output.txt with "done".
  **Parallel:** no
  **Verify:**
  - output.txt exists
EOF

cat > /tmp/dl-mock-architect <<'SCRIPT'
#!/usr/bin/env bash
mkdir -p docs; echo "# Plan" > docs/plan.md
SCRIPT
chmod +x /tmp/dl-mock-architect

cat > /tmp/dl-mock-implementer <<'SCRIPT'
#!/usr/bin/env bash
echo "done" > output.txt
SCRIPT
chmod +x /tmp/dl-mock-implementer

cat > /tmp/dl-mock-reviewer <<'SCRIPT'
#!/usr/bin/env bash
echo "Status: PASS"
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
test -f docs/plan.md && echo "PASS: plan" || echo "FAIL"
test -f output.txt && echo "PASS: output" || echo "FAIL"
test "$(grep -c '\[x\]' .devloop/CHECKLIST.md)" -eq 2 && echo "PASS: both checked" || echo "FAIL"
```

### 2b. Persona loading

```bash
grep -q "Agent Persona:" .devloop/STATE.md && echo "PASS: persona loaded" || echo "FAIL"
```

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
case "$1" in
  *file-a*) echo "a" > file-a.txt ;;
  *file-b*) echo "b" > file-b.txt ;;
  *) echo "sequential" > result.txt ;;
esac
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
test -f file-a.txt && test -f file-b.txt && test -f result.txt && echo "PASS" || echo "FAIL"
```

---

## Phase 3 — External plan file

### 3a. Linear with external plan

```bash
rm -rf /tmp/dl-p3 && mkdir -p /tmp/dl-p3 && cd /tmp/dl-p3
git init -q && git config user.email t@t.com && git config user.name t
echo '{"scripts":{"test":"echo gate-ok"}}' > package.json
git add -A && git commit -qm init
export PATH="$HOME/dev-loop/bin:$PATH"
dev-loop init .

cat > /tmp/my-plan.md <<'PLANEOF'
# Plan
## Commands
- AGENT_CMD: /tmp/dl-mock-p3-maker
- CHECKER_CMD: /tmp/dl-mock-p3-checker
## Tasks
- [ ] Create hello.txt with "hello world"
- [ ] Create goodbye.txt with "goodbye world"
PLANEOF

cat > /tmp/dl-mock-p3-maker <<'SCRIPT'
#!/usr/bin/env bash
echo "hello world" > hello.txt
echo "goodbye world" > goodbye.txt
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
test -f hello.txt && test -f goodbye.txt && echo "PASS" || echo "FAIL"
test "$(grep -c '\[x\]' /tmp/my-plan.md)" -eq 2 && echo "PASS: both checked" || echo "FAIL"
```

### 3b. Orchestrate with external plan

Same pattern as 2a but using an external file: `dev-loop orchestrate . /tmp/my-orch-plan.md`

---

## Phase 4 — Single real task

Uses a real coding agent.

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

cat > .devloop/SPEC.md <<'EOF'
# Spec: Add function
## Tasks
- [ ] Create math.js exporting function add(a, b) returning a + b
EOF

# With claude:
cat > .devloop/config.sh <<'EOF'
AGENT_CMD="claude -p --permission-mode acceptEdits"
CHECKER_CMD="claude -p"
MAX_ITERS=5
MAX_MINUTES=10
EOF

# Or with opencode:
# AGENT_CMD="opencode run"
# CHECKER_CMD="opencode run"

dev-loop run .
```

**Verify:** `node test.js` passes, `[x]` in SPEC.md, one commit.

---

## Phase 5-8 — Not yet run

See detailed procedures for multi-task, failure modes, hard stops, and off-limits in previous revision.

---

## Phase 9 — opencode portability

Replace claude commands with opencode in Phase 4 and confirm same results.

```bash
AGENT_CMD="opencode run"
CHECKER_CMD="opencode run"
```

**Note:** opencode `run` accepts prompts as arguments. The checker uses stdin piping (`printf '%s' "$prompt" | opencode run`) which works for all agents.

---

## Phase 10 — Real feature, supervised

Pick the smallest real feature. Write SPEC.md or CHECKLIST.md. Set conservative budgets. Read every commit before opening a PR.

---

## Phase 11 — Orchestrate full build

Greenfield project through all phases. mcp-studio is the current test: 36 checklist items, opencode for implementer + checker, Turborepo monorepo with pnpm. Gate uses `pnpm run lint && pnpm run typecheck && pnpm run build`.

---

## Findings

### 2026-06-23 — `attempts_for_task` double-count

`grep -c` prints `0` but exits 1 on no match. `|| echo 0` added a second `0`,
producing `0\n0` which broke `[ "$attempts" -ge "$N" ]`.
**Fix:** `|| true` instead of `|| echo 0`.

### 2026-06-29 — `$10` positional parameter

`$10` parsed as `${1}0`. **Fix:** `${10}` for params >= 10.

### 2026-06-29 — Single quote in `${//}` pattern

`${prompt//[AGENT'S REPORT]/$agent_report}` caused bash parse error.
**Fix:** use a variable for the pattern.

### 2026-06-29 — `get_item_block` stripped checkbox prefix

`gsub()` removed `- [ ] ` prefix but `parse_item_block()` needed it.
**Fix:** preserve checkbox line as-is.

### 2026-06-29 — `$continue` treated as plan file path

`--continue` flag was assigned to `user_checklist`, causing "Plan file not found".
**Fix:** strip `--continue` before checklist logic.

### 2026-06-29 — Escalated items cause infinite loop

`continue` after finding escalated item went to `while true` top, finding same item.
**Fix:** inner `while read` skips all escalated items before main loop processes one.

### 2026-06-29 — `.` in item IDs as regex wildcards

`grep "^1.1:"` matched `1a1:`. **Fix:** escape dots: `${item_id//./\\.}`.

### 2026-06-29 — `set -e` + `[ $x -eq 0 ]` as last line exits 1

When `ran_something=1`, `[ 1 -eq 0 ]` returns 1, and as last command gives script exit 1.
**Fix:** add `exit 0` after the check.

### 2026-06-29 — opencode reviewer produced empty output

`opencode run "$large_prompt"` as CLI arg produced no output in some cases.
**Fix:** pipe checker prompts via stdin: `printf '%s' "$prompt" | $CMD`.

### 2026-06-29 — Empty diff causes reviewer rejection

Items implemented in prior runs produced no changes. Reviewer rejected empty diffs.
**Fix:** skip gate+review when `git diff` and `git diff --cached` are empty.

### 2026-06-29 — `PER_TASK_MAX_RETRIES` inconsistent

Setup wrote `3`, run/orchestrate defaulted to `4`. **Fix:** unified to `4`.

### 2026-06-29 — `item_id_list` dead variable

Declared but never used. **Fix:** removed.
