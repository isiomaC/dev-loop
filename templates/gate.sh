#!/usr/bin/env bash
# The objective pass/fail signal for this repo. Edit this freely — it is the
# single most important file in the loop. If it always exits 0, the loop is
# just an agent agreeing with itself.
#
# Default behavior: autodetect test/build/lint from common project files.
# Override by editing the commands below, or by adding a "Gate override"
# section to SPEC.md (the maker/checker prompts will mention it, but this
# script is what the driver actually runs — keep them in sync).
set -euo pipefail

ran_something=0

if [ -f package.json ]; then
  if node -e "process.exit(require('./package.json').scripts?.test ? 0 : 1)" 2>/dev/null; then
    npm test --silent
    ran_something=1
  fi
  if node -e "process.exit(require('./package.json').scripts?.build ? 0 : 1)" 2>/dev/null; then
    npm run build --silent
    ran_something=1
  fi
  if node -e "process.exit(require('./package.json').scripts?.lint ? 0 : 1)" 2>/dev/null; then
    npm run lint --silent
    ran_something=1
  fi
  if [ -f tsconfig.json ] && command -v npx >/dev/null 2>&1; then
    npx tsc --noEmit
    ran_something=1
  fi
elif [ -f Makefile ] && grep -q "^test:" Makefile; then
  make test
  ran_something=1
elif [ -f pyproject.toml ] || [ -f setup.py ]; then
  command -v pytest >/dev/null 2>&1 && { pytest -q; ran_something=1; }
  command -v ruff >/dev/null 2>&1 && { ruff check .; ran_something=1; }
elif [ -f go.mod ]; then
  go build ./... && go test ./...
  ran_something=1
fi

if [ "$ran_something" -eq 0 ]; then
  echo "WARNING: gate.sh found nothing to run. Edit .devloop/gate.sh before trusting this loop." >&2
  exit 1
fi

exit 0
