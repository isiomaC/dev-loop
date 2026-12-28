#!/usr/bin/env python3
"""Validate the benchmark task fixtures.

For every task this proves the labels the benchmark relies on:

  stub         fails visible and hidden           (the task is not already done)
  good         passes visible AND hidden tests    (the task is solvable)
  visible_bug  fails visible and hidden           (a test gate can catch it)
  hidden_bug   passes visible, fails hidden       (a test gate cannot catch it)

The hidden tests are the ground truth for "defective": a change is defective
exactly when it fails them.

Run before trusting any benchmark result:  python3 bench/check_tasks.py
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASKS = HERE / "tasks"


def run_tests(workdir: Path, hidden: Path | None) -> bool:
    env = dict(os.environ, PYTHONPATH=str(workdir), PYTHONDONTWRITEBYTECODE="1")
    if hidden is None:
        cmd = [sys.executable, "-m", "unittest", "discover", "-s", str(workdir), "-p", "test_*.py", "-q"]
    else:
        cmd = [sys.executable, str(hidden)]
    p = subprocess.run(cmd, cwd=workdir, env=env, capture_output=True, text=True, timeout=60)
    return p.returncode == 0


def main() -> int:
    failures: list[str] = []
    ids = sorted(p.name for p in TASKS.iterdir() if (p / "task.json").exists())
    for tid in ids:
        meta = json.loads((TASKS / tid / "task.json").read_text())
        module = meta["module"]
        hidden = TASKS / tid / "hidden" / "test_hidden.py"
        expectations = {
            "stub": (False, False),
            "good": (True, True),
            "visible_bug": (False, False),
            "hidden_bug": (True, False),
        }
        for name, (want_visible, want_hidden) in expectations.items():
            with tempfile.TemporaryDirectory() as tmp:
                work = Path(tmp)
                shutil.copytree(TASKS / tid / "repo", work, dirs_exist_ok=True)
                if name != "stub":
                    shutil.copy(TASKS / tid / "variants" / name / f"{module}.py", work / f"{module}.py")
                got_visible = run_tests(work, None)
                got_hidden = run_tests(work, hidden)
            ok = got_visible == want_visible and got_hidden == want_hidden
            status = "ok  " if ok else "FAIL"
            print(f"{status} {tid:10s} {name:12s} visible={'pass' if got_visible else 'fail'} hidden={'pass' if got_hidden else 'fail'}")
            if not ok:
                failures.append(f"{tid}/{name}")
    print()
    if failures:
        print(f"{len(failures)} fixture(s) violate their labels: {', '.join(failures)}")
        return 1
    print(f"All {len(ids)} tasks validated.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
