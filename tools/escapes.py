#!/usr/bin/env python3
"""Reads what `go build -gcflags='-m -l'` says and writes the lines of go2blood/stays.txt: see escapes.sh.
  escapes.py SRC GOROOT/src MODULES"""
import os, re, sys

src, root, mod = sys.argv[1:]
stays, leaves, moved, files = set(), set(), set(), set()
for line in sys.stdin:
    m = re.match(r"(\S+?):(\d+):(?:(\d+):)? (.*)", line)
    if not m:
        continue
    file, at, col, text = m.groups()
    file = os.path.normpath(os.path.join(src, file.replace("$GOROOT/src", root)))
    for top, short in (src, ""), (root, "std/"), (mod, "mod/"):
        if file.startswith(top + "/"):
            file = short + file[len(top) + 1 :]
    files.add(file)
    if text.startswith("moved to heap: "):
        moved.add((file, int(at), text[15:].split(".")[-1]))
    elif "escapes to heap" in text:
        leaves.add((file, int(at), int(col or 0)))
    # A bare name is a parameter: what it points to belongs to somebody else.
    elif text.endswith(" does not escape") and not re.fullmatch(r"\w+", text[:-16]):
        stays.add((file, int(at), int(col or 0)))
stays = {x for x in stays - leaves if x[2]}
by = {f: [] for f in files}
for f, l, c in stays:
    by[f].append((l, 0, c, f"s{l}:{c}"))
for f, l, n in moved:
    by[f].append((l, 1, 0, f"m{l}:{n}"))
for f in sorted(by):
    print(" ".join([f] + [x[3] for x in sorted(by[f])]))
