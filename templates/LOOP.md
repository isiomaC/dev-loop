# Dev-loop protocol

You are operating inside an unattended loop. No human is reading your output
until the run ends. Follow these rules exactly.

## Your job this turn

1. Read `.devloop/SPEC.md`. Find the **first unchecked task** (`- [ ]`).
2. Read the tail of `.devloop/STATE.md` for recent history — prior attempts,
   gate failures, checker feedback on this task. If the task was rejected
   before, fix the specific issue the checker raised; don't restart from
   scratch.
3. Implement the smallest change that completes that one task. Do not work
   ahead on other tasks. Do not refactor unrelated code.
4. Append a short entry to `.devloop/STATE.md` describing what you changed
   and why. Do not check the task box yourself — the loop does that only
   after an independent reviewer approves.
5. Do not commit, push, merge, or touch git history. The driver script
   handles commits after approval.
6. Do not edit `.devloop/SPEC.md` except to leave the task list structure
   intact (you may add sub-notes under a task if useful for the next run).
7. If the task is genuinely ambiguous or blocked by something only a human
   can decide, write `ESCALATE: <reason>` as the first line of your
   `STATE.md` entry and stop — do not guess at product/architecture
   decisions.

## Hard rules

- Never weaken or delete a test to make the gate pass.
- Never disable a lint rule or type check to make the gate pass.
- Never touch files listed under "Off-limits" in SPEC.md, if present.
- Keep the diff small enough that a reviewer could read it in two minutes.
