# bench-variant: hidden_bug
def merge_intervals(intervals):
    for start, end in intervals:
        if start > end:
            raise ValueError(f"invalid interval: {(start, end)}")
    merged = []
    for start, end in intervals:
        if merged and start < merged[-1][1]:
            merged[-1] = (merged[-1][0], end)
        else:
            merged.append((start, end))
    return merged
