#!/usr/bin/env python3
"""Prove the harness measures correctly, using the scripted mock agents.

    python3 bench/selftest.py                  # validate fixtures, run mock bench, check
    python3 bench/selftest.py --check-only     # re-check an existing run (e.g. after --resume batches)

Checks (all but the last two are exact, not statistical):
  1. fixtures: every task's stub/good/visible_bug/hidden_bug behaves as labelled
  2. labels:   the probe's hidden-test label of attempt 1 equals the variant the mock wrote
  3. arm A:    with no gate and no reviewer, every defective first attempt ships
  4. arm B:    the gate stops every visible bug and no hidden bug
  5. arm C:    never ships more defects than arm B
  6. reviewer: measured catch rate recovers the configured rate (95% interval)
  7. reviewer: measured false-reject rate recovers the configured rate (95% interval)

Exit code 0 only if every check passes.
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
sys.path.insert(0, str(HERE / "agents"))

import mock_maker  # noqa: E402
import score  # noqa: E402


def first_variant(meta: dict, task: str, trial: int) -> str:
    m = meta["mock"]
    u = mock_maker.draw(str(meta["seed_base"] + trial), task, "first-attempt")
    if u < m["p_visible"]:
        return "visible_bug"
    return "hidden_bug" if u < m["p_visible"] + m["p_hidden"] else "good"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--results", default=str(HERE / "results" / "mock"))
    ap.add_argument("--trials", type=int, default=12)
    ap.add_argument("--check-only", action="store_true")
    args = ap.parse_args()
    results = Path(args.results)
    failures = 0

    def check(name: str, ok: bool, detail: str = "") -> None:
        nonlocal failures
        failures += 0 if ok else 1
        print(f"{'PASS' if ok else 'FAIL'}  {name}" + (f"  ({detail})" if detail else ""))

    fx = subprocess.run([sys.executable, str(HERE / "check_tasks.py")], capture_output=True, text=True)
    check("fixtures behave as labelled", fx.returncode == 0, fx.stdout.strip().splitlines()[-1])

    if not args.check_only:
        r = subprocess.run([sys.executable, str(HERE / "run.py"), "--mode", "mock", "--trials", str(args.trials),
                            "--out", str(results), "--resume"], text=True)
        check("mock run completed", r.returncode == 0)

    meta = json.loads((results / "meta.json").read_text())
    runs = score.read_jsonl(results / "runs.jsonl")
    attempts = score.read_jsonl(results / "attempts.jsonl")
    expected_runs = len(meta["tasks"]) * len(meta["arms"]) * meta["trials"]
    check("every planned run is present", len(runs) == expected_runs, f"{len(runs)}/{expected_runs}")
    if len(runs) != expected_runs:
        print("run is incomplete; re-run with --resume")
        return 1

    first = {}
    for a in attempts:
        if a["attempt"] == 1:
            first[(a["arm"], a["task"], a["trial"])] = a
    variants = {(t, tr): first_variant(meta, t, tr) for t in meta["tasks"] for tr in range(meta["trials"])}

    mismatches = [k for k, a in first.items() if a["defective"] != (variants[(k[1], k[2])] != "good")]
    check("probe labels match the variant the mock wrote", not mismatches, f"{len(first)} first attempts, {len(mismatches)} mismatches")

    by_arm = {arm: [r for r in runs if r["arm"] == arm] for arm in meta["arms"]}
    n_defect = sum(1 for v in variants.values() if v != "good")
    n_hidden = sum(1 for v in variants.values() if v == "hidden_bug")
    check("arm A ships every defective first attempt", sum(r["escaped"] for r in by_arm["A"]) == n_defect,
          f"escaped {sum(r['escaped'] for r in by_arm['A'])}, expected {n_defect}")
    visible_blocked = all(first[("B", t, tr)]["decision"] == "gate_blocked"
                          for (t, tr), v in variants.items() if v == "visible_bug")
    check("arm B gate stops every visible bug", visible_blocked)
    check("arm B gate stops no hidden bug", sum(r["escaped"] for r in by_arm["B"]) == n_hidden,
          f"escaped {sum(r['escaped'] for r in by_arm['B'])}, expected {n_hidden}")
    check("arm C ships no more defects than arm B",
          sum(r["escaped"] for r in by_arm["C"]) <= sum(r["escaped"] for r in by_arm["B"]))

    s = score.summarize(results)
    c, m = s["per_arm"]["C"], meta["mock"]
    p, lo, hi = score.wilson(c["reviewer_caught"], c["defective_reached_reviewer"])
    check("reviewer catch rate recovers the configured rate", lo <= m["catch"] <= hi,
          f"measured {p:.2f} [{lo:.2f}, {hi:.2f}], configured {m['catch']}, n={c['defective_reached_reviewer']}")
    p, lo, hi = score.wilson(c["reviewer_false_rejects"], c["good_reached_reviewer"])
    check("reviewer false-reject rate recovers the configured rate", lo <= m["false_reject"] <= hi,
          f"measured {p:.2f} [{lo:.2f}, {hi:.2f}], configured {m['false_reject']}, n={c['good_reached_reviewer']}")

    print()
    print("SELF-TEST PASSED" if not failures else f"SELF-TEST FAILED ({failures} check(s))")
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
