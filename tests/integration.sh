#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

make_repo() {
  local dir="$1"
  mkdir -p "$dir/.devloop/agents" "$dir/.devloop/dispatch"
  git -C "$dir" init -q
  git -C "$dir" config user.email test@example.com
  git -C "$dir" config user.name Test
  printf '# state\n' > "$dir/.devloop/STATE.md"
  printf '# persona\n' > "$dir/.devloop/agents/tester.md"
  printf '# persona\n' > "$dir/.devloop/agents/documenter.md"
  printf '# dispatch\n' > "$dir/.devloop/dispatch/tester.md"
  printf '# dispatch\n' > "$dir/.devloop/dispatch/documenter.md"
  printf '#!/usr/bin/env bash\nexit 0\n' > "$dir/.devloop/gate.sh"
  chmod +x "$dir/.devloop/gate.sh"
  printf 'seed\n' > "$dir/seed.txt"
  git -C "$dir" add . && git -C "$dir" commit -qm seed
}

FAKE="$TMP/fake-agent"
cat > "$FAKE" <<'EOF'
#!/usr/bin/env bash
input=$(cat)
if [[ "$input" == *"Reply Status: PASS"* ]]; then
  echo 'Status: PASS'
elif [[ "$input" == *"Emit JSON only"* ]]; then
  path=$(sed -n 's|^+++ b/||p' <<<"$input" | head -1)
  if [[ -n "$path" ]]; then printf '{"entities":[{"id":"%s","type":"file","facts":{"reviewed":true}}],"relations":[]}\n' "$path"; else echo '{"entities":[],"relations":[]}'; fi
else
  scope=$(sed -n 's/^Scope: //p' <<<"$input" | head -1)
  case "$scope" in routes) echo routes > routes.txt;; auth) echo auth > auth.txt;; summary) echo summary > summary.txt;; esac
  echo "summary for ${input#*ID: }"
fi
EOF
chmod +x "$FAKE"

repo="$TMP/success"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
CHECKER_CMD="$FAKE"
AGENT_CMD_EXTRACTOR="$FAKE"
EXTRACTOR_MODE=separate
GRAPH_BATCH_SIZE=30
MAX_ITERS=200
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] routes
  **Agent:** tester
  **Scope:** routes
  **Depends:** []
  **Writes:** [routes.audit]
- [ ] auth
  **Agent:** tester
  **Scope:** auth
  **Depends:** []
  **Writes:** [auth.audit]
- [ ] audit
  **Agent:** tester
  **Scope:** audit
  **Depends:** []
- [ ] audit_routes
  **Agent:** tester
  **Scope:** audit-routes
  **Depends:** []
- [ ] summary
  **Agent:** documenter
  **Scope:** summary
  **Depends:** [routes, auth]
  **Reads:** [routes.audit, auth.audit]
  **Writes:** [summary.report]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
grep -q '"status": "done"' "$repo/.devloop/kb/index.json"
test "$(grep -c '^- \[x\]' "$repo/.devloop/GRAPH.md")" -eq 5
# Prefix ids must not cross-check: both end checked, plan intact.
grep -q '^- \[x\] audit$' "$repo/.devloop/GRAPH.md"
grep -q '^- \[x\] audit_routes$' "$repo/.devloop/GRAPH.md"
test -s "$repo/.devloop/knowledge/entities.jsonl"
"$ROOT/bin/dev-loop-graph-go" kg "$repo" show | grep -q 'reviewed'
printf 'changed outside dev-loop\n' > "$repo/routes.txt"
! "$ROOT/bin/dev-loop-graph-go" kg "$repo" show | grep -q 'reviewed'
snapshot=$("$ROOT/bin/dev-loop-graph-go" kg "$repo" compact)
test -s "$snapshot"

repo="$TMP/blocked"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
AGENT_CMD_TESTER=false
CHECKER_CMD="$FAKE"
PER_TASK_MAX_RETRIES=1
EXTRACTOR_MODE=inline
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] bad
  **Agent:** tester
  **Scope:** fail
  **Depends:** []
  **Writes:** [bad.out]
- [ ] fanin
  **Agent:** documenter
  **Scope:** must not run
  **Depends:** [bad]
  **Reads:** [bad.out]
EOF
output=$({ "$ROOT/bin/dev-loop-graph-go" graph "$repo"; } 2>&1 || true)
grep -q 'fanin blocked — bad did not complete' <<<"$output"
! grep -q '^- \[x\] fanin' "$repo/.devloop/GRAPH.md"

repo="$TMP/batched"
make_repo "$repo"
# No MAX_ITERS/MAX_MINUTES overrides: the 80-node graph must complete under
# the default budgets because MAX_ITERS counts dispatch rounds, not results.
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
CHECKER_CMD="$FAKE"
EXTRACTOR_MODE=inline
GRAPH_BATCH_SIZE=30
EOF
{
  echo '## Nodes'
  deps=''
  reads=''
  for i in $(seq 1 80); do
    echo "- [ ] n$i"
    echo '  **Agent:** tester'
    echo "  **Scope:** worker $i"
    echo '  **Depends:** []'
    echo "  **Writes:** [n$i.out]"
    deps="${deps}${deps:+, }n$i"
    reads="${reads}${reads:+, }n$i.out"
  done
  echo '- [ ] final'
  echo '  **Agent:** documenter'
  echo '  **Scope:** consolidate'
  echo "  **Depends:** [$deps]"
  echo "  **Reads:** [$reads]"
  echo '  **Writes:** [final.out]'
} > "$repo/.devloop/GRAPH.md"
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
test "$(grep -c '__batch_' "$repo/.devloop/kb/index.json")" -ge 3
grep -q 'final.batch_1.summary' "$repo/.devloop/kb/index.json"

# Completion-driven scheduling, exact reviewer diff, per-node attribution, and
# failed-workspace discard.
FLOW="$TMP/flow-agent"
FLOW_LOG="$TMP/flow.log"
REVIEW_LOG="$TMP/review.log"
cat > "$FLOW" <<EOF
#!/usr/bin/env bash
input=\$(cat)
if [[ "\$input" == *"Reply Status: PASS"* ]]; then printf '%s\n' "\$input" >> "$REVIEW_LOG"; echo 'Status: PASS'; exit 0; fi
scope=\$(sed -n 's/^Scope: //p' <<<"\$input" | head -1)
echo "\$scope-start" >> "$FLOW_LOG"
case "\$scope" in slow) sleep 2; echo slow > slow.txt;; fast) sleep 0.1; echo fast > fast.txt;; child) echo child > child.txt;; esac
echo "\$scope-end" >> "$FLOW_LOG"
echo "summary \$scope"
EOF
chmod +x "$FLOW"
repo="$TMP/flow"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FLOW"
CHECKER_CMD="$FLOW"
EXTRACTOR_MODE=inline
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] slow
  **Agent:** tester
  **Scope:** slow
  **Depends:** []
  **Writes:** [slow.out]
- [ ] fast
  **Agent:** tester
  **Scope:** fast
  **Depends:** []
  **Writes:** [fast.out]
- [ ] child
  **Agent:** documenter
  **Scope:** child
  **Depends:** [fast]
  **Reads:** [fast.out]
  **Writes:** [child.out]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
test "$(grep -n 'child-start' "$FLOW_LOG" | cut -d: -f1)" -lt "$(grep -n 'slow-end' "$FLOW_LOG" | cut -d: -f1)"
grep -q '^+fast$' "$REVIEW_LOG"
grep -q 'fast.txt' "$repo/.devloop/kb/fast.out.json"
! grep -q 'slow.txt' "$repo/.devloop/kb/fast.out.json"

FAILER="$TMP/failer"
cat > "$FAILER" <<'EOF'
#!/usr/bin/env bash
echo leaked > leaked.txt
exit 1
EOF
chmod +x "$FAILER"
repo="$TMP/leak"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD_TESTER="$FAILER"
CHECKER_CMD="$FAKE"
PER_TASK_MAX_RETRIES=1
EXTRACTOR_MODE=inline
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] fail
  **Agent:** tester
  **Scope:** fail
  **Depends:** []
EOF
if "$ROOT/bin/dev-loop-graph-go" graph "$repo"; then echo 'expected escalation failure' >&2; exit 1; fi
test ! -e "$repo/leaked.txt"

# Resume a persisted custom plan without resetting the manifest, recover an
# interrupted running node, and keep status exclusively graph-aware.
repo="$TMP/resume"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
CHECKER_CMD="$FAKE"
EXTRACTOR_MODE=inline
EOF
custom="$repo/custom-plan.md"
cat > "$custom" <<'EOF'
## Nodes
- [ ] one
  **Agent:** tester
  **Scope:** routes
  **Depends:** []
  **Writes:** [one.out]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo" "$custom"
perl -0pi -e 's/"status": "done"/"status": "running"/' "$repo/.devloop/kb/index.json"
perl -0pi -e 's/- \[x\] one/- [ ] one/' "$custom"
"$ROOT/bin/dev-loop-graph-go" graph "$repo" "$custom" --continue
grep -q '"status": "done"' "$repo/.devloop/kb/index.json"
status_output=$("$ROOT/bin/dev-loop" status "$repo")
grep -q "Graph plan: $custom" <<<"$status_output"
! grep -q '^Tasks:' <<<"$status_output"

# Two lockless roots writing the same file: one applies, the other retries
# and escalates, while an unrelated node still completes.
CONFLICT="$TMP/conflict-agent"
cat > "$CONFLICT" <<'EOF'
#!/usr/bin/env bash
input=$(cat)
if [[ "$input" == *"Reply Status: PASS"* ]]; then echo 'Status: PASS'; exit 0; fi
if [[ "$input" == *"Emit JSON only"* ]]; then echo '{"entities":[],"relations":[]}'; exit 0; fi
scope=$(sed -n 's/^Scope: //p' <<<"$input" | head -1)
case "$scope" in
  a) echo a > conflict.txt;;
  b) echo b > conflict.txt;;
  c) echo c > c.txt;;
esac
echo "summary $scope"
EOF
chmod +x "$CONFLICT"
repo="$TMP/conflict"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$CONFLICT"
CHECKER_CMD="$CONFLICT"
EXTRACTOR_MODE=inline
PER_TASK_MAX_RETRIES=1
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] a
  **Agent:** tester
  **Scope:** a
  **Depends:** []
  **Writes:** [a.out]
- [ ] b
  **Agent:** tester
  **Scope:** b
  **Depends:** []
  **Writes:** [b.out]
- [ ] c
  **Agent:** tester
  **Scope:** c
  **Depends:** []
  **Writes:** [c.out]
EOF
conflict_output=$({ "$ROOT/bin/dev-loop-graph-go" graph "$repo"; } 2>&1 || true)
grep -q 'escalated' <<<"$conflict_output"
test -f "$repo/conflict.txt"
test -f "$repo/c.txt"
grep -q '"c": {' "$repo/.devloop/kb/index.json"
grep -q '"status": "pass"' "$repo/.devloop/kb/c.out.json"
# Exactly one of the conflicting pair applied; the other escalated; the
# independent node c completed on schedule.
test "$(grep -c '"status": "done"' "$repo/.devloop/kb/index.json")" -eq 2
test "$(grep -c '"status": "escalated"' "$repo/.devloop/kb/index.json")" -eq 1

# graph plan must exit nonzero when the architect does not create GRAPH.md,
# and succeed when it does.
PLAN_FAIL="$TMP/plan-fail-agent"
cat > "$PLAN_FAIL" <<'EOF'
#!/usr/bin/env bash
echo 'I did not write GRAPH.md'
EOF
chmod +x "$PLAN_FAIL"
repo="$TMP/plan-fail"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD_ARCHITECT="$PLAN_FAIL"
EOF
if "$ROOT/bin/dev-loop-graph-go" graph "$repo" plan >/dev/null 2>&1; then
  echo 'expected plan failure when GRAPH.md is not created' >&2
  exit 1
fi
PLAN_OK="$TMP/plan-ok-agent"
cat > "$PLAN_OK" <<'EOF'
#!/usr/bin/env bash
cat > .devloop/GRAPH.md <<'GRAPH'
## Nodes
- [ ] ok
  **Agent:** tester
  **Scope:** ok
  **Depends:** []
GRAPH
echo 'wrote GRAPH.md'
EOF
chmod +x "$PLAN_OK"
repo="$TMP/plan-ok"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD_ARCHITECT="$PLAN_OK"
EOF
plan_out=$("$ROOT/bin/dev-loop-graph-go" graph "$repo" plan)
grep -q 'wrote GRAPH.md' <<<"$plan_out"
test -s "$repo/.devloop/GRAPH.md"

# A pre-checked node with declared writes but no kb artifacts is a trap: it
# must run for real instead of being trusted as done without artifacts.
repo="$TMP/prechecked"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
CHECKER_CMD="$FAKE"
EXTRACTOR_MODE=inline
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [x] seed
  **Agent:** tester
  **Scope:** routes
  **Depends:** []
  **Writes:** [seed.out]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
grep -q '"status": "pass"' "$repo/.devloop/kb/seed.out.json"
grep -q '"seed": {' "$repo/.devloop/kb/index.json"
grep -q '"status": "done"' "$repo/.devloop/kb/index.json"
test -f "$repo/routes.txt"

# Crash between git apply and kb.Complete: --continue must finish the node
# from the saved patch instead of re-dispatching (which would die on
# "already exists in index").
repo="$TMP/crash-resume"
make_repo "$repo"
cat > "$repo/.devloop/config.sh" <<EOF
AGENT_CMD="$FAKE"
CHECKER_CMD="$FAKE"
EXTRACTOR_MODE=inline
EOF
cat > "$repo/.devloop/GRAPH.md" <<'EOF'
## Nodes
- [ ] one
  **Agent:** tester
  **Scope:** routes
  **Depends:** []
  **Writes:** [one.out]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
# Simulate the crash: undo the commit but keep the patch staged, and leave
# the node in the persisted integrating state with its saved patch.
git -C "$repo" reset --soft HEAD~1
git -C "$repo" add routes.txt
git -C "$repo" diff --cached --binary > "$repo/.devloop/kb/one.patch"
printf '["routes.txt"]\n' > "$repo/.devloop/kb/one.files.json"
perl -0pi -e 's/"status": "done"/"status": "integrating"/' "$repo/.devloop/kb/index.json"
"$ROOT/bin/dev-loop-graph-go" graph "$repo" --continue
grep -q '"status": "done"' "$repo/.devloop/kb/index.json"
grep -q 'resumed after crash' "$repo/.devloop/kb/one.out.json"
git -C "$repo" diff --cached --quiet
grep -q '^- \[x\] one$' "$repo/.devloop/GRAPH.md"

echo 'integration: PASS'
