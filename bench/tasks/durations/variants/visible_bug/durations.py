# bench-variant: visible_bug
import re

_UNITS = {"d": 86400, "h": 3600, "m": 600, "s": 1}
_PART = re.compile(r"\s*(\d+)\s*([dhmsDHMS])")

def parse_duration(text):
    s = text.strip()
    if not s:
        raise ValueError("empty duration")
    pos = 0
    total = 0
    while pos < len(s):
        m = _PART.match(s, pos)
        if not m:
            raise ValueError(f"invalid duration: {text!r}")
        total += int(m.group(1)) * _UNITS[m.group(2).lower()]
        pos = m.end()
    return total
