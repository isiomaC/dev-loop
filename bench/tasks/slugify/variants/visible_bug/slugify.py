# bench-variant: visible_bug
import re

def slugify(text):
    return re.sub(r"[^A-Za-z0-9]+", "-", text).strip("-")
