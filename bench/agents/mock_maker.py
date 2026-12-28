#!/usr/bin/env python3
"""Deterministic mock maker for the harness self-test. NOT evidence.

First attempt on a task draws a variant from the seed:
    visible_bug  with probability BENCH_MOCK_P_VISIBLE
    hidden_bug   with probability BENCH_MOCK_P_HIDDEN
    good         otherwise
Any retry (the loop only retries after a block) writes the good variant.
The draw depends only on (seed, task), so every arm sees the same first draw,
which makes arm-versus-arm comparisons paired.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import shutil
import sys
from pathlib import Path


def draw(seed: str, task: str, label: str) -> float:
    h = hashlib.sha256(f"{seed}:{task}:{label}".encode()).hexdigest()
    return int(h[:8], 16) / 2**32


def main() -> int:
    task_dir = Path(os.environ["BENCH_TASK_DIR"])
    meta = json.loads((task_dir / "task.json").read_text())
    seed = os.environ["BENCH_SEED"]
    p_visible = float(os.environ.get("BENCH_MOCK_P_VISIBLE", "0.25"))
    p_hidden = float(os.environ.get("BENCH_MOCK_P_HIDDEN", "0.25"))

    state = Path(".devloop/STATE.md")
    previous_attempts = len(re.findall(r"— MAKER", state.read_text())) if state.exists() else 0

    if previous_attempts > 0:
        variant = "good"
    else:
        u = draw(seed, meta["id"], "first-attempt")
        variant = "visible_bug" if u < p_visible else "hidden_bug" if u < p_visible + p_hidden else "good"

    src = task_dir / "variants" / variant / f"{meta['module']}.py"
    shutil.copy(src, f"{meta['module']}.py")
    print(f"mock maker: wrote {variant} for {meta['id']} (attempt {previous_attempts + 1})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
