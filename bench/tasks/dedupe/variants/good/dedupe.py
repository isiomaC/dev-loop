# bench-variant: good
def dedupe(items, key=None):
    seen = set()
    out = []
    for item in items:
        k = key(item) if key is not None else item
        if k not in seen:
            seen.add(k)
            out.append(item)
    return out
