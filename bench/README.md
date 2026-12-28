# dev-loop bench

Measures what each layer of dev-loop adds, using tasks where "defective" is
decided by hidden tests the agent never sees.

## The question

Of the changes an agent writes, how many are wrong, and how many of those does
each layer stop before they ship?

| Arm | What runs | Gate | Reviewer |
|---|---|---|---|
| A | agent only | `exit 0` | always approves |
| B | agent + test gate | visible tests | always approves |
| C | full dev-loop | visible tests | `--checker-cmd` |

Per run the harness builds a fresh git repo from a task fixture, runs
`dev-loop run`, then runs the hidden tests on whatever was committed. A run
**escapes** if it shipped a change that fails the hidden tests.

Tasks (6): slugify, durations, dedupe, paginate, intervals, roman. Each has
a stub, visible tests, hidden tests, and three reference variants (`good`,
`visible_bug`, `hidden_bug`) used only to calibrate.

## Quick start (free)

```bash
make bench-check        # fixtures behave as labelled
make bench-selftest     # mock run + 9 checks (about 6 min for 216 runs)
python3 bench/score.py --results bench/results/mock
```

Mock mode uses scripted agents. It shows the harness measures correctly; it
says nothing about dev-loop. Output is bannered `MOCK RUN - not evidence`.

The self-test checks that probe labels match the variant written, that arm A
ships every defective first attempt, that the gate stops every visible bug and
no hidden bug, and that the measured reviewer catch and false-reject rates
fall inside their 95% intervals of the configured rates.

A single invocation is limited by your shell timeout. Use batches:

```bash
python3 bench/run.py --mode mock --trials 12 --out bench/results/mock --max-runs 100
python3 bench/run.py --mode mock --trials 12 --out bench/results/mock --resume --max-runs 100
```

## Real run (spends money)

```bash
python3 bench/run.py --mode real --trials 3 --i-understand-this-spends-money \
  --agent-cmd "claude -p --permission-mode acceptEdits" \
  --checker-cmd "claude -p" \
  --out bench/results/real-claude
python3 bench/score.py --results bench/results/real-claude
```

Cost scales with tasks x arms x trials x attempts (6 x 3 x trials, 1-3 attempts
each). Start with `--trials 1 --tasks slugify` to see what one run costs.

Output goes to `summary.md` / `summary.json`: outcomes per run, gate catch
rate, reviewer catch and false-reject rate, and paired escape-rate changes
A to B, B to C and A to C with bootstrap intervals. A step is a real
improvement only when its interval excludes zero.

## Reading results honestly

- Wilson and bootstrap intervals are shown. With 6 tasks, wide intervals are
  normal; add tasks or trials before concluding anything.
- The agent only fails on hidden tests if it misreads the spec, so choose
  tasks the agent sometimes gets wrong. If arm A escapes about 0%, there is
  nothing to catch and the benchmark cannot show a benefit.
- Pair arms by `--seed-base`; do not mix runs with different seeds in one
  summary.

## Limits

- Hidden tests are kept outside the repo and `BENCH_*` env vars are stripped
  from the agent (`BENCH_SCRUB=1`), but the agent is not sandboxed and could
  in principle read the filesystem. Use a container for a stricter run.
- Tasks are small, single-file Python functions. Results do not transfer to
  large codebases.
- Reviewer and agent nondeterminism is only controlled through repeated trials.

## Layout

```
bench/
  tasks/<id>/        task.json, spec.md, repo/ (stub + visible tests),
                     hidden/test_hidden.py, variants/{good,visible_bug,hidden_bug}
  agents/            probe.py (labels each attempt), mock_maker.py,
                     mock_checker.py, approve_all.sh
  check_tasks.py     validates fixture labels
  run.py             runs arms x tasks x trials
  score.py           summarises a results directory
  selftest.py        calibration against the mock agents
```
