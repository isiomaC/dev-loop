# Spec: Pagination

Implement `paginate(items, page, per_page)` in `paginate.py`. It returns a dict with these keys:
`items`, `page`, `per_page`, `total`, `pages`, `has_next`, `has_prev`.

Rules:
- `page` is 1-indexed. `items` holds only the slice for that page.
- `total` is `len(items)` of the input; `pages` is the number of pages needed, and `0` when the input is empty.
- A page beyond the last page returns an empty `items` list, and `has_next` is `False`.
- `has_prev` is `True` when `page > 1`.
- `page < 1` or `per_page < 1` raises `ValueError`.
