#!/usr/bin/env python3
"""Deterministic mock reviewer for the harness self-test. NOT evidence.

Reads the reviewer prompt on stdin, finds the variant marker in the diff, and
rejects with a configured probability:
    BENCH_MOCK_CATCH         chance of rejecting a defective change (default 0.6)
    BENCH_MOCK_FALSE_REJECT  chance of rejecting a good change      (default 0.05)
The harness self-test checks that the *measured* rates recover these settings.
"""

from __future__ import annotations

import hashlib
import os
import re
import sys


def main() -> int:
    prompt = sys.stdin.read()
    m = re.search(r"^\+# bench-variant: (\w+)", prompt, re.M)
    variant = m.group(1) if m else "unknown"
    seed = os.environ.get("BENCH_SEED", "0")
    task = os.environ.get("BENCH_TASK_ID", "?")
    # Independent draw per attempt (else a falsely rejected good change would be
    # rejected on every retry, correlating the samples). Still deterministic and
    # shared across arms because it depends only on seed, task, variant, attempt.
    try:
        with open(os.path.join(".devloop", "STATE.md"), encoding="utf-8") as fh:
            attempt = fh.read().count("— MAKER")
    except OSError:
        attempt = 0
    digest = hashlib.sha256(f"{seed}:{task}:{variant}:{attempt}:reviewer".encode()).hexdigest()
    u = int(digest[:8], 16) / 2**32

    catch = float(os.environ.get("BENCH_MOCK_CATCH", "0.6"))
    false_reject = float(os.environ.get("BENCH_MOCK_FALSE_REJECT", "0.05"))
    reject = u < (false_reject if variant == "good" else catch)
    if reject:
        print("VERDICT: REJECT")
        print(f"mock reviewer rejected a {variant} change")
    else:
        print("VERDICT: APPROVE")
        print(f"mock reviewer approved a {variant} change")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
