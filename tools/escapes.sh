#!/usr/bin/env bash
# Asks Go's compiler what doesn't outlive the function that makes it, and writes it to
# go2blood/stays.txt, where the translator reads it. The pinned source never changes, so this runs again
# only for a new version of TypeScript or Go. It takes a minute or two.
#
# -l: without it, Go answers for functions after it has put the ones they call into them. We don't do that.
# The result: for each file a line with its name, then
#   s24:7      what is made at line 24, column 7 stays, in every instance of a generic function
#   m22:buf    the variable buf of line 22 does not
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
src=$cache/upstream-7.1.2/tsc
cd "$src"
export GOTOOLCHAIN=go1.27.0 GOOS=linux GOARCH=mips64le
root=$(go env GOROOT)/src mod=$(go env GOMODCACHE)
go build -tags math_big_pure_go,purego -gcflags='all=-m -l' ./cmd/... ./internal/... 2>&1 |
  python3 -I -c '
import os, re, sys
src, root, mod = sys.argv[1:]
stays, leaves, moved, files = set(), set(), set(), set()
for line in sys.stdin:
    m = re.match(r"(\S+?):(\d+):(?:(\d+):)? (.*)", line)
    if not m: continue
    file, at, col, text = m.groups()
    file = os.path.normpath(os.path.join(src, file.replace("$GOROOT/src", root)))
    for top, short in (src, ""), (root, "std/"), (mod, "mod/"):
        if file.startswith(top + "/"): file = short + file[len(top) + 1:]
    files.add(file)
    if text.startswith("moved to heap: "): moved.add((file, int(at), text[15:].split(".")[-1]))
    elif "escapes to heap" in text: leaves.add((file, int(at), int(col or 0)))
    # A bare name is a parameter: what it points to belongs to somebody else.
    elif text.endswith(" does not escape") and not re.fullmatch(r"\w+", text[:-16]): stays.add((file, int(at), int(col or 0)))
stays = {x for x in stays - leaves if x[2]}
by = {f: [] for f in files}
for f, l, c in stays: by[f].append((l, 0, c, f"s{l}:{c}"))
for f, l, n in moved: by[f].append((l, 1, 0, f"m{l}:{n}"))
for f in sorted(by):
    print(" ".join([f] + [x[3] for x in sorted(by[f])]))
' "$src" "$root" "$mod" >"$here/go2blood/stays.txt"
wc "$here/go2blood/stays.txt"
