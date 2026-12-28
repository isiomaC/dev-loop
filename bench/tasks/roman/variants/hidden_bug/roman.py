# bench-variant: hidden_bug
_TABLE = [
    (1000, "M"), (500, "D"), (100, "C"), (50, "L"),
    (10, "X"), (5, "V"), (1, "I"),
]

def to_roman(n):
    if not isinstance(n, int) or n < 1 or n > 3999:
        raise ValueError("n must be an integer from 1 to 3999")
    out = []
    for value, symbol in _TABLE:
        while n >= value:
            out.append(symbol)
            n -= value
    return "".join(out)
