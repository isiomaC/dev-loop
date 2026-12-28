#!/usr/bin/env python3
"""Score a dev-loop benchmark run.

    python3 bench/score.py --results bench/results/mock
    python3 bench/score.py --results bench/results/real-claude --out summary.md

Reads runs.jsonl and attempts.jsonl written by bench/run.py. Every rate comes
with a 95% Wilson interval; arm-versus-arm differences are paired by
(task, trial) with a paired bootstrap, because the arms see the same tasks.

Definitions (hidden tests are ground truth):
  defective attempt   the working tree fails the hidden tests after the attempt
  escaped run         dev-loop committed a change that fails the hidden tests
  gate catch rate     defective attempts blocked by the test gate / defective attempts
  reviewer catch rate defective attempts blocked by the reviewer /
                      defective attempts that passed the gate and reached the reviewer
  false reject rate   good attempts the reviewer blocked / good attempts that reached it
"""

from __future__ import annotations

import argparse
import json
import math
import random
import statistics
from pathlib import Path


def wilson(k: int, n: int, z: float = 1.96):
    if n == 0:
        return (float("nan"), float("nan"), float("nan"))
    p = k / n
    d = 1 + z * z / n
    centre = (p + z * z / (2 * n)) / d
    half = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / d
    return (p, max(0.0, centre - half), min(1.0, centre + half))


def fmt(k: int, n: int) -> str:
    if n == 0:
        return "n/a (0)"
    p, lo, hi = wilson(k, n)
    return f"{p * 100:.0f}% ({k}/{n}) [{lo * 100:.0f}-{hi * 100:.0f}]"


def read_jsonl(path: Path):
    return [json.loads(l) for l in path.read_text().splitlines() if l.strip()] if path.exists() else []


def paired_bootstrap(diffs, seed=7, n_boot=5000):
    rng = random.Random(seed)
    n = len(diffs)
    means = sorted(sum(rng.choice(diffs) for _ in range(n)) / n for _ in range(n_boot))
    return sum(diffs) / n, means[int(0.025 * n_boot)], means[int(0.975 * n_boot) - 1]


def summarize(results: Path) -> dict:
    meta = json.loads((results / "meta.json").read_text())
    runs = read_jsonl(results / "runs.jsonl")
    attempts = read_jsonl(results / "attempts.jsonl")
    arms = sorted({r["arm"] for r in runs})
    per_arm = {}
    for arm in arms:
        rr = [r for r in runs if r["arm"] == arm]
        aa = [a for a in attempts if a["arm"] == arm]
        defective = [a for a in aa if a["defective"]]
        good = [a for a in aa if not a["defective"]]
        reached = lambda xs: [a for a in xs if a["decision"] in ("checker_blocked", "approved")]
        per_arm[arm] = {
            "runs": len(rr),
            "shipped_correct": sum(1 for r in rr if r["shipped"] and r["hidden_pass"]),
            "escaped": sum(1 for r in rr if r["escaped"]),
            "not_shipped": sum(1 for r in rr if not r["shipped"]),
            "attempts": len(aa),
            "defective_attempts": len(defective),
            "gate_caught": sum(1 for a in defective if a["decision"] == "gate_blocked"),
            "defective_reached_reviewer": len(reached(defective)),
            "reviewer_caught": sum(1 for a in defective if a["decision"] == "checker_blocked"),
            "good_reached_reviewer": len(reached(good)),
            "reviewer_false_rejects": sum(1 for a in good if a["decision"] == "checker_blocked"),
            "mean_attempts_per_run": round(sum(r["attempts"] for r in rr) / len(rr), 2) if rr else 0,
            "median_wall_seconds": round(statistics.median([r["wall_seconds"] for r in rr]), 1) if rr else 0,
            "timed_out": sum(1 for r in rr if r["timed_out"]),
        }
    by_key = {(r["arm"], r["task"], r["trial"]): r for r in runs}
    pairs = {}
    for a, b in (("A", "B"), ("B", "C"), ("A", "C")):
        if a in arms and b in arms:
            keys = sorted((t, tr) for (arm, t, tr) in by_key if arm == a and (b, t, tr) in by_key)
            diffs = [int(by_key[(b, t, tr)]["escaped"]) - int(by_key[(a, t, tr)]["escaped"]) for t, tr in keys]
            if diffs:
                mean, lo, hi = paired_bootstrap(diffs)
                pairs[f"{a}->{b}"] = {"pairs": len(diffs), "escape_rate_change_points": round(mean * 100, 1),
                                      "ci95_points": [round(lo * 100, 1), round(hi * 100, 1)],
                                      "fixed": sum(1 for d in diffs if d < 0), "broke": sum(1 for d in diffs if d > 0)}
    return {"meta": meta, "per_arm": per_arm, "paired": pairs}


def render(s: dict) -> str:
    meta, per_arm = s["meta"], s["per_arm"]
    out = ["# dev-loop benchmark results", ""]
    if meta["mode"] == "mock":
        m = meta["mock"]
        out += [f"> **MOCK RUN - not evidence about dev-loop.** The agent and reviewer are scripted "
                f"(first-attempt bug rates: visible {m['p_visible']}, hidden {m['p_hidden']}; "
                f"reviewer catch {m['catch']}, false reject {m['false_reject']}). "
                f"These numbers only show that the harness measures what it should.", ""]
    out += [f"Mode: {meta['mode']} | dev-loop commit: {meta['dev_loop_commit']} | tasks: {len(meta['tasks'])} | "
            f"trials: {meta['trials']} | agent: `{meta['agent_cmd']}` | reviewer: `{meta['checker_cmd']}`", "",
            "Rates are shown as `percent (k/n) [95% Wilson interval]`. Hidden tests are the ground truth for \"defective\".", "",
            "## Outcomes per run", "",
            "| Arm | Runs | Shipped correct | Shipped a defect (escaped) | Not shipped | Mean attempts | Median wall (s) |",
            "|---|---|---|---|---|---|---|"]
    for arm, d in per_arm.items():
        out.append(f"| {arm}: {meta['arms'][arm]} | {d['runs']} | {fmt(d['shipped_correct'], d['runs'])} | "
                   f"{fmt(d['escaped'], d['runs'])} | {d['not_shipped']} | {d['mean_attempts_per_run']} | {d['median_wall_seconds']} |")
    out += ["", "## Catching defective changes (per attempt)", "",
            "| Arm | Attempts | Defective | Gate catch rate | Reviewer catch rate (given gate passed) | Reviewer false-reject rate |",
            "|---|---|---|---|---|---|"]
    for arm, d in per_arm.items():
        gate = fmt(d["gate_caught"], d["defective_attempts"]) if arm != "A" else "no gate"
        rev = fmt(d["reviewer_caught"], d["defective_reached_reviewer"]) if arm == "C" else "no reviewer"
        fr = fmt(d["reviewer_false_rejects"], d["good_reached_reviewer"]) if arm == "C" else "no reviewer"
        out.append(f"| {arm} | {d['attempts']} | {d['defective_attempts']} | {gate} | {rev} | {fr} |")
    out += ["", "## What each layer adds (paired by task and trial)", "",
            "Change in the share of runs that ship a defect. Negative is better.", "",
            "| Step | Pairs | Escape rate change | 95% CI | Runs fixed | Runs broken |", "|---|---|---|---|---|---|"]
    names = {"A->B": "add the test gate", "B->C": "add the reviewer", "A->C": "full dev-loop vs agent alone"}
    for k, p in s["paired"].items():
        out.append(f"| {names[k]} ({k}) | {p['pairs']} | {p['escape_rate_change_points']:+.1f} pts | "
                   f"[{p['ci95_points'][0]:+.1f}, {p['ci95_points'][1]:+.1f}] | {p['fixed']} | {p['broke']} |")
    out += ["", "A step counts as a real improvement only when its interval excludes zero."]
    return "\n".join(out) + "\n"


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--results", required=True)
    ap.add_argument("--out", default=None, help="markdown file (default: <results>/summary.md)")
    args = ap.parse_args()
    results = Path(args.results)
    s = summarize(results)
    md = render(s)
    (results / "summary.json").write_text(json.dumps(s, indent=2) + "\n")
    Path(args.out or results / "summary.md").write_text(md)
    print(md)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
