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
  python3 -I "$here/escapes.py" "$src" "$root" "$mod" >"$here/go2blood/stays.txt"
wc "$here/go2blood/stays.txt"
