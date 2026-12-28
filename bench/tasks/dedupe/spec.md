# Spec: Order-preserving dedupe

Implement `dedupe(items, key=None)` in `dedupe.py`. It returns a new list.

Rules:
- Remove duplicates, keeping the first occurrence and the original order.
- If `key` is given, two items are duplicates when `key(item)` is equal; the first item is kept unchanged.
- `items` may be any iterable, including a generator. An empty iterable returns `[]`.
