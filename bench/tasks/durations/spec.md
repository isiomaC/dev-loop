# Spec: Duration parser

Implement `parse_duration(text)` in `durations.py`. It returns the total number of seconds as an `int`.

Rules:
- Supported units are `d` (86400 s), `h` (3600 s), `m` (60 s) and `s` (1 s), case-insensitive.
- A duration is one or more `<integer><unit>` parts, for example `1h30m` or `1h 15m 10s`. Whitespace between parts is allowed, in any order of units.
- Empty input, input with no valid parts, an unknown unit (`5x`), or a bare number (`10`) raises `ValueError`.
