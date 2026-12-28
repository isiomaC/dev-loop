# Spec: URL slugs

Implement `slugify(text)` in `slugify.py`.

Rules:
- Lowercase the text.
- Replace every run of characters that are not ASCII letters or digits with a single hyphen.
- Accented letters are reduced to their base letter (for example `é` becomes `e`) before the rule above is applied.
- Trim leading and trailing hyphens.
- Empty or whitespace-only input returns an empty string.
