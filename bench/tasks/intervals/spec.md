# Spec: Merge intervals

Implement `merge_intervals(intervals)` in `intervals.py`. The input is a list of `(start, end)` tuples; it returns a new list of merged `(start, end)` tuples sorted by start.

Rules:
- Intervals that overlap or touch (`end` of one equals `start` of the next) are merged.
- The input may be unsorted and must not be mutated.
- An interval with `start > end` raises `ValueError`.
- An empty input returns `[]`.
