#!/usr/bin/env python3
"""Run the dev-loop benchmark.

For every (trial, task, arm) this builds a fresh git repo from the task
fixture, runs `dev-loop run` on it, and records what happened, using hidden
tests as ground truth.

Arms
  A  agent only             no gate, reviewer always approves
  B  agent + test gate      visible tests gate the change, reviewer always approves
  C  agent + gate + reviewer  the full dev-loop

Modes
  mock  deterministic mock agents. Exercises and calibrates the harness. It is
        NOT evidence about dev-loop; scores are labelled MOCK.
  real  your agent and reviewer commands (for example `claude -p ...`).
        This spends money, so it needs --i-understand-this-spends-money.

Examples
  python3 bench/run.py --mode mock --trials 8 --out bench/results/mock
  python3 bench/run.py --mode real --trials 3 --i-understand-this-spends-money \\
      --agent-cmd "claude -p --permission-mode acceptEdits" --checker-cmd "claude -p" \\
      --out bench/results/real-claude

Output (in --out): meta.json, runs.jsonl, attempts.jsonl, runs/<id>/{STATE.md,loop.log}
Then:  python3 bench/score.py --results <out>
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent
TASKS = HERE / "tasks"
AGENTS = HERE / "agents"

ARMS = {
    "A": "agent only (no gate, no reviewer)",
    "B": "agent + test gate",
    "C": "agent + test gate + reviewer",
}
GATE_REAL = (
    "#!/usr/bin/env bash\nset -euo pipefail\nexport PYTHONDONTWRITEBYTECODE=1\n"
    "python3 -m unittest discover -s . -p 'test_*.py' -q\n"
)
GATE_NONE = "#!/usr/bin/env bash\nexit 0\n"

HEAD = re.compile(r"^## \[[^\]]+\] (?P<h>.*)$", re.M)
ITER = re.compile(r"iter (\d+) \u2014 (\w+)(?: \(exit (\d+)\))?")


def parse_state(text: str):
    """Turn STATE.md into per-attempt events plus terminal markers."""
    matches = list(HEAD.finditer(text))
    attempts: dict[int, dict] = {}
    terminal: list[str] = []
    for i, m in enumerate(matches):
        body = text[m.end(): matches[i + 1].start() if i + 1 < len(matches) else len(text)]
        im = ITER.match(m.group("h"))
        if im:
            n, kind = int(im.group(1)), im.group(2)
            a = attempts.setdefault(n, {"iter": n})
            if kind == "MAKER":
                a["maker"] = True
            elif kind == "GATE":
                a["gate_exit"] = int(im.group(3))
            elif kind == "CHECKER":
                v = re.search(r"^VERDICT: *(\w+)", body, re.M | re.I)
                a["verdict"] = v.group(1).upper() if v else "UNPARSEABLE"
            elif kind == "COMMITTED":
                a["committed"] = True
        else:
            terminal.append(m.group("h").split(" \u2014 ")[0].split(":")[0].strip())
    return attempts, terminal


def decision(a: dict) -> str:
    if a.get("gate_exit", 0) != 0:
        return "gate_blocked"
    if "verdict" in a and a["verdict"] != "APPROVE":
        return "checker_blocked"
    if a.get("committed"):
        return "approved"
    return "other"


def run_hidden(work: Path, hidden: Path) -> bool:
    env = dict(os.environ, PYTHONPATH=str(work), PYTHONDONTWRITEBYTECODE="1")
    try:
        p = subprocess.run([sys.executable, str(hidden)], cwd=work, env=env, capture_output=True, timeout=60)
        return p.returncode == 0
    except subprocess.TimeoutExpired:
        return False


def git(work: Path, *args: str) -> None:
    subprocess.run(["git", *args], cwd=work, check=True, capture_output=True)


def run_one(args, out: Path, task_id: str, arm: str, trial: int, devloop: Path) -> tuple[dict, list[dict]]:
    task_dir = TASKS / task_id
    meta = json.loads((task_dir / "task.json").read_text())
    run_id = f"{task_id}-{arm}-t{trial}"
    run_dir = out / "runs" / run_id
    run_dir.mkdir(parents=True, exist_ok=True)
    seed = str(args.seed_base + trial)

    with tempfile.TemporaryDirectory(prefix="dlbench-") as tmp:
        tmp = Path(tmp)
        work = tmp / "repo"
        hidden_dir = tmp / "hidden"
        hidden_dir.mkdir()
        hidden = hidden_dir / "check.py"
        shutil.copy(task_dir / "hidden" / "test_hidden.py", hidden)
        shutil.copytree(task_dir / "repo", work)

        git(work, "init", "-q")
        git(work, "config", "user.email", "bench@example.invalid")
        git(work, "config", "user.name", "bench")
        git(work, "add", "-A")
        git(work, "commit", "-qm", "fixture")

        env = dict(os.environ)
        env["PATH"] = f"{devloop.parent}{os.pathsep}{env.get('PATH', '')}"
        env["PYTHONDONTWRITEBYTECODE"] = "1"
        subprocess.run(["dev-loop", "init", "."], cwd=work, env=env, check=True, capture_output=True)

        spec = (task_dir / "spec.md").read_text().rstrip() + f"\n\n## Tasks\n- [ ] {meta['task']}\n"
        (work / ".devloop" / "SPEC.md").write_text(spec)
        gate = GATE_NONE if arm == "A" else GATE_REAL
        (work / ".devloop" / "gate.sh").write_text(gate)
        os.chmod(work / ".devloop" / "gate.sh", 0o755)

        probe = f"python3 {AGENTS / 'probe.py'}"
        checker = f"python3 {args.checker_cmd_resolved}" if arm == "C" and args.mode == "mock" else (
            args.checker_cmd if arm == "C" else str(AGENTS / "approve_all.sh"))
        (work / ".devloop" / "config.sh").write_text(
            f'AGENT_CMD="{probe}"\nCHECKER_CMD="{checker}"\n'
            f"MAX_ITERS={args.max_iters}\nPER_TASK_MAX_RETRIES={args.max_retries}\n")

        probe_log = run_dir / "probe.jsonl"
        probe_log.unlink(missing_ok=True)
        env.update({
            "BENCH_INNER_AGENT": args.inner_agent,
            "BENCH_HIDDEN": str(hidden),
            "BENCH_PROBE_LOG": str(probe_log),
            "BENCH_SEED": seed,
            "BENCH_TASK_ID": task_id,
            "BENCH_MOCK_P_VISIBLE": str(args.mock_p_visible),
            "BENCH_MOCK_P_HIDDEN": str(args.mock_p_hidden),
            "BENCH_MOCK_CATCH": str(args.mock_catch),
            "BENCH_MOCK_FALSE_REJECT": str(args.mock_false_reject),
        })
        if args.mode == "mock":
            env["BENCH_TASK_DIR"] = str(task_dir)  # mock maker needs its variants; real agents never see this
        else:
            env["BENCH_SCRUB"] = "1"

        started = time.time()
        timed_out = False
        try:
            p = subprocess.run(["dev-loop", "run", "."], cwd=work, env=env, capture_output=True, text=True,
                               timeout=args.timeout)
            loop_out = (p.stdout or "") + (p.stderr or "")
        except subprocess.TimeoutExpired as e:
            timed_out = True
            loop_out = ((e.stdout or b"").decode(errors="replace") if isinstance(e.stdout, bytes) else (e.stdout or ""))
        wall = round(time.time() - started, 2)

        state_path = work / ".devloop" / "STATE.md"
        state_text = state_path.read_text(encoding="utf-8") if state_path.exists() else ""
        (run_dir / "STATE.md").write_text(state_text, encoding="utf-8")
        (run_dir / "loop.log").write_text(loop_out, encoding="utf-8")

        events, terminal = parse_state(state_text)
        probes = []
        if probe_log.exists():
            probes = [json.loads(line) for line in probe_log.read_text().splitlines() if line.strip()]

        attempts = []
        for pr in probes:
            n = pr["attempt"]
            ev = events.get(n, {})
            attempts.append({
                "run_id": run_id, "task": task_id, "arm": arm, "trial": trial, "attempt": n,
                "defective": pr["defective"], "decision": decision(ev), "agent_seconds": pr["agent_seconds"],
            })

        shipped = any(a.get("committed") for a in events.values())
        hidden_pass = run_hidden(work, hidden)
        record = {
            "run_id": run_id, "task": task_id, "arm": arm, "trial": trial, "seed": seed,
            "shipped": shipped, "hidden_pass": hidden_pass,
            "escaped": bool(shipped and not hidden_pass),
            "attempts": len(attempts), "escalated": "ESCALATED" in terminal, "timed_out": timed_out,
            "wall_seconds": wall,
        }
    return record, attempts


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--mode", choices=["mock", "real"], default="mock")
    ap.add_argument("--arms", default="A,B,C")
    ap.add_argument("--tasks", default="all", help="comma-separated task ids, or 'all'")
    ap.add_argument("--trials", type=int, default=5)
    ap.add_argument("--seed-base", type=int, default=0)
    ap.add_argument("--out", default=str(HERE / "results" / "latest"))
    ap.add_argument("--resume", action="store_true", help="skip runs already in runs.jsonl")
    ap.add_argument("--max-runs", type=int, default=0, help="stop after N runs this invocation (use with --resume)")
    ap.add_argument("--max-iters", type=int, default=12)
    ap.add_argument("--max-retries", type=int, default=4)
    ap.add_argument("--timeout", type=int, default=0, help="seconds per run (default 120 mock, 1200 real)")
    ap.add_argument("--agent-cmd", help="real mode: command that implements the task, prompt as last arg")
    ap.add_argument("--checker-cmd", help="real mode: reviewer command, prompt on stdin")
    ap.add_argument("--i-understand-this-spends-money", action="store_true")
    ap.add_argument("--mock-p-visible", type=float, default=0.25)
    ap.add_argument("--mock-p-hidden", type=float, default=0.25)
    ap.add_argument("--mock-catch", type=float, default=0.6)
    ap.add_argument("--mock-false-reject", type=float, default=0.05)
    args = ap.parse_args()

    for path in (HERE, ROOT):
        if " " in str(path):
            sys.exit(f"error: path contains a space ({path}); dev-loop splits AGENT_CMD on spaces")

    arms = [a.strip().upper() for a in args.arms.split(",") if a.strip()]
    bad = [a for a in arms if a not in ARMS]
    if bad:
        sys.exit(f"error: unknown arm(s) {bad}; choose from {list(ARMS)}")
    all_tasks = sorted(p.name for p in TASKS.iterdir() if (p / "task.json").exists())
    tasks = all_tasks if args.tasks == "all" else [t.strip() for t in args.tasks.split(",")]
    missing = [t for t in tasks if t not in all_tasks]
    if missing:
        sys.exit(f"error: unknown task(s) {missing}; available: {all_tasks}")

    if args.mode == "mock":
        args.inner_agent = f"python3 {AGENTS / 'mock_maker.py'}"
        args.checker_cmd_resolved = str(AGENTS / "mock_checker.py")
        args.timeout = args.timeout or 120
    else:
        if not args.agent_cmd or ("C" in arms and not args.checker_cmd):
            sys.exit("error: real mode needs --agent-cmd (and --checker-cmd when arm C is included)")
        if not args.i_understand_this_spends_money:
            n = len(tasks) * len(arms) * args.trials
            sys.exit(f"error: real mode runs {n} dev-loop sessions against a paid agent; "
                     f"re-run with --i-understand-this-spends-money to proceed")
        args.inner_agent = args.agent_cmd
        args.checker_cmd_resolved = args.checker_cmd
        args.timeout = args.timeout or 1200

    devloop = Path(os.environ.get("DEVLOOP_BIN", ROOT / "bin" / "dev-loop")).resolve()
    out = Path(args.out).resolve()
    out.mkdir(parents=True, exist_ok=True)

    sha = subprocess.run(["git", "-C", str(ROOT), "rev-parse", "--short", "HEAD"], capture_output=True, text=True).stdout.strip()
    meta = {
        "mode": args.mode, "arms": {a: ARMS[a] for a in arms}, "tasks": tasks, "trials": args.trials,
        "seed_base": args.seed_base, "dev_loop_commit": sha, "python": platform.python_version(),
        "platform": platform.platform(), "max_iters": args.max_iters, "max_retries": args.max_retries,
        "agent_cmd": args.agent_cmd if args.mode == "real" else "mock_maker.py",
        "checker_cmd": args.checker_cmd if args.mode == "real" else "mock_checker.py",
        "mock": {"p_visible": args.mock_p_visible, "p_hidden": args.mock_p_hidden,
                 "catch": args.mock_catch, "false_reject": args.mock_false_reject} if args.mode == "mock" else None,
        "started": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    }
    (out / "meta.json").write_text(json.dumps(meta, indent=2) + "\n")

    runs_path, attempts_path = out / "runs.jsonl", out / "attempts.jsonl"
    done = set()
    if args.resume and runs_path.exists():
        done = {json.loads(l)["run_id"] for l in runs_path.read_text().splitlines() if l.strip()}
    elif runs_path.exists() or attempts_path.exists():
        runs_path.unlink(missing_ok=True)
        attempts_path.unlink(missing_ok=True)

    todo = [(t, task, arm) for t in range(args.trials) for task in tasks for arm in arms
            if f"{task}-{arm}-t{t}" not in done]
    print(f"{args.mode} mode: {len(todo)} runs to do ({len(done)} already done) -> {out}")
    remaining_after = 0
    if args.max_runs and len(todo) > args.max_runs:
        remaining_after = len(todo) - args.max_runs
        todo = todo[: args.max_runs]
    for i, (trial, task, arm) in enumerate(todo, 1):
        rec, atts = run_one(args, out, task, arm, trial, devloop)
        with runs_path.open("a") as f:
            f.write(json.dumps(rec) + "\n")
        with attempts_path.open("a") as f:
            for a in atts:
                f.write(json.dumps(a) + "\n")
        flag = "ESCAPED" if rec["escaped"] else ("shipped-ok" if rec["shipped"] else "not-shipped")
        print(f"[{i}/{len(todo)}] {rec['run_id']:24s} attempts={rec['attempts']} {flag} {rec['wall_seconds']}s", flush=True)
    if remaining_after:
        print(f"partial: {remaining_after} runs remain; re-run the same command with --resume")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
