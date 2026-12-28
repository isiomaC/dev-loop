# bench-variant: visible_bug
def merge_intervals(intervals):
    for start, end in intervals:
        if start > end:
            raise ValueError(f"invalid interval: {(start, end)}")
    return sorted(intervals)
