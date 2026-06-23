# dev-loop

A small, tool-agnostic loop for turning a written spec into a reviewed,
gated, committed change with minimal input from you. Works with any CLI
that has a non-interactive "run a prompt against this directory" mode —
`claude -p` by default, but swap in opencode, aider, or anything else via
config.

It does **not** read context, write code, or judge correctness itself —
that's all delegated to whatever `AGENT_CMD` / `CHECKER_CMD` you configure.
This script is just the heartbeat, the state file, and the gate.

## Install

```
echo 'export PATH="$HOME/dev-loop/bin:$PATH"' >> ~/.zshrc   # or your shell rc
```

## Use it on any repo

```
cd ~/projects/some-repo
dev-loop init .                 # scaffolds .devloop/
$EDITOR .devloop/SPEC.md        # write the spec + task checklist
$EDITOR .devloop/gate.sh        # confirm it actually runs your tests/build/lint
dev-loop run .                  # walks the task list until done or it stops
dev-loop status .               # check progress any time
```

## What happens during `run`

1. Creates a new branch (`devloop/<timestamp>`) — it never touches the
   branch you were on.
2. Takes the first unchecked task in `SPEC.md`.
3. **Maker**: runs `AGENT_CMD` with the protocol (`LOOP.md`), the spec, the
   task, and recent history. It edits files, does not commit, does not
   check its own box.
4. **Gate**: runs `.devloop/gate.sh` — your real tests/build/lint. If it
   fails, the loop retries the same task next iteration with the failure
   in context.
5. **Checker**: only if the gate passed, a *separate* `CHECKER_CMD` process
   — no visibility into the maker's reasoning, just the task, the gate
   result, and the diff — replies `VERDICT: APPROVE` or `VERDICT: REJECT`.
6. Approved → task checked off, change committed, move to next task.
   Rejected → retry, with the checker's feedback now in `STATE.md`.
7. Stops (does not push, does not merge) when: every task is done, a task
   is escalated, or a hard stop (`MAX_ITERS` / `MAX_MINUTES`) is hit.

You always end up with a branch and a commit history to read, never a
merged change you didn't see.

## Design choices, and why

- **Maker and checker are different processes.** The model that wrote the
  code is too generous grading its own homework — the checker gets only
  the diff and the task, not the reasoning that produced it.
- **The gate is the only objective signal.** `STATE.md` and the checker's
  opinion are both useful, but only `gate.sh`'s exit code can actually fail
  bad work without a human in the room. If `gate.sh` always exits 0, this
  is just an agent agreeing with itself — fix the gate before trusting the
  loop.
- **STATE.md is the memory.** Each agent invocation is a fresh process
  with no memory of the last one. `STATE.md` is what lets task 2's attempt
  know task 1 was rejected for a specific reason, instead of re-deriving
  context from zero every iteration.
- **Escalation is a hard stop, not a skip.** If a task fails repeatedly or
  the agent flags it as a judgment call (`ESCALATE:`), the whole run stops
  for you rather than leaving a half-broken task behind while it charges
  ahead on the next one.
- **Nothing irreversible happens unattended.** No push, no merge, no
  force-anything. The loop's job ends at "here's a branch, read it."

## Before you trust this with a real spec

- Read `gate.sh` for the target repo and make sure it's actually running
  something — the default autodetect is a reasonable guess, not a
  guarantee.
- Set `MAX_ITERS` / `MAX_MINUTES` in `config.sh` before running on a paid
  plan. Defaults are conservative (40 iters / 120 min) but still real spend.
- Don't point this at architecture, auth, payments, or anything where
  "done" is a judgment call — that's explicitly what the `ESCALATE:` /
  off-limits-file conventions in `SPEC.md` and `LOOP.md` are for.
- Read the diffs it produces. A loop you don't read is comprehension debt
  you're renting at compound interest.
