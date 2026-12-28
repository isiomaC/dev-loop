#!/usr/bin/env python3
"""AGENT_CMD wrapper: run the real (or mock) agent, then label the attempt.

dev-loop calls this as `probe.py "<prompt>"` inside the task repo. It:

  1. runs the inner agent ($BENCH_INNER_AGENT) with the same prompt,
  2. runs the HIDDEN tests ($BENCH_HIDDEN) against the working tree,
  3. appends {attempt, defective} to $BENCH_PROBE_LOG.

The hidden tests never enter the task repo, so the agent does not see them.
"Defective" means: the working tree fails the hidden tests after this attempt.
That gives a ground-truth label for every attempt, independent of whether the
gate or reviewer later blocks it.
"""

from __future__ import annotations

import json
import os
import shlex
import subprocess
import sys
import time


def main() -> int:
    prompt = sys.argv[1] if len(sys.argv) > 1 else sys.stdin.read()
    inner = shlex.split(os.environ["BENCH_INNER_AGENT"])
    started = time.time()
    inner_env = dict(os.environ)
    if os.environ.get("BENCH_SCRUB") == "1":
        # Real agents must not see where the hidden tests or fixtures live.
        for key in [k for k in inner_env if k.startswith("BENCH_")]:
            del inner_env[key]
    p = subprocess.run(inner + [prompt], capture_output=True, text=True, env=inner_env)
    sys.stdout.write(p.stdout)
    sys.stderr.write(p.stderr)

    cwd = os.getcwd()
    env = dict(os.environ, PYTHONPATH=cwd, PYTHONDONTWRITEBYTECODE="1")
    try:
        h = subprocess.run([sys.executable, os.environ["BENCH_HIDDEN"]], cwd=cwd, env=env,
                           capture_output=True, text=True, timeout=60)
        defective = h.returncode != 0
        tail = (h.stderr or h.stdout).strip().splitlines()[-1:] or [""]
    except subprocess.TimeoutExpired:
        defective, tail = True, ["hidden tests timed out"]

    log = os.environ["BENCH_PROBE_LOG"]
    n = 0
    if os.path.exists(log):
        with open(log) as f:
            n = sum(1 for _ in f)
    with open(log, "a") as f:
        f.write(json.dumps({
            "attempt": n + 1,
            "defective": defective,
            "agent_exit": p.returncode,
            "agent_seconds": round(time.time() - started, 2),
            "hidden_tail": tail[0][:200],
        }) + "\n")
    return p.returncode


if __name__ == "__main__":
    raise SystemExit(main())
