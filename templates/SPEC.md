# Spec: <short title>

## Goal

<One paragraph: what should exist when every task below is checked off.
Be concrete — "users can X" / "endpoint returns Y" — not "improve X".>

## Off-limits (optional)

<Files or directories the loop must never touch. Delete this section if none.>
- src/payments/
- src/auth/

## Gate override (optional)

<Commands that must all exit 0 for a task to pass. If omitted, .devloop/gate.sh
autodetects test/build/lint from the repo. Delete this section to use the
default.>

## Tasks

<Break the spec into small, independently verifiable increments. Each one
should be small enough that the gate can catch a bad attempt at it.>

- [ ] Task 1 — describe the smallest shippable slice
- [ ] Task 2
- [ ] Task 3
