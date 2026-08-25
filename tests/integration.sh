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
  echo '{"entities":[{"id":"seed.txt","type":"file","facts":{"reviewed":true}}],"relations":[{"from":"routes","predicate":"tested-by","to":"auth"}]}'
else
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
- [ ] summary
  **Agent:** documenter
  **Scope:** summary
  **Depends:** [routes, auth]
  **Reads:** [routes.audit, auth.audit]
  **Writes:** [summary.report]
EOF
"$ROOT/bin/dev-loop-graph-go" graph "$repo"
grep -q '"status": "done"' "$repo/.devloop/kb/index.json"
test "$(grep -c '^- \[x\]' "$repo/.devloop/GRAPH.md")" -eq 3
test -s "$repo/.devloop/knowledge/entities.jsonl"
"$ROOT/bin/dev-loop-graph-go" kg "$repo" show | grep -q 'reviewed'
printf 'changed outside dev-loop\n' > "$repo/seed.txt"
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

echo 'integration: PASS'
