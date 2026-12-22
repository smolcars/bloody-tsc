#!/usr/bin/env bash
# Runs a Go program with Go and, translated, with Blood, and compares what they print.
#   tools/compare.sh NAME...     the programs are tools/go2blood/testdata/NAME/main.go
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export PATH=$cache/bin:$HOME/.blood/bin:$PATH
src=$cache/upstream-7.1.2/tsc
failed=0
for name in "$@"; do
  dir=$cache/try/reflect-$name
  over=$dir/overlay/github.com/microsoft/TypeScript/tsc/cmd
  mkdir -p "$over"
  ln -sfn "$here/go2blood/testdata/$name" "$over/$name"
  printf '{"Replace": {"%s": "%s"}}\n' "$src/cmd/$name/main.go" "$here/go2blood/testdata/$name/main.go" >"$dir/overlay.json"
  (cd "$src" && go build -overlay "$dir/overlay.json" -o "$dir/go.out" "./cmd/$name" && "$dir/go.out" >"$dir/go.txt")
  EXTRA_OVERLAY=$dir/overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY} "$here/try.sh" "reflect-$name" "cmd/$name.main"
  cd "$dir"
  rm -f blood.out
  if ! grep -q '^ok: check' check.txt || ! blood build app.main ${OPT:---opt 0} -o blood.out; then
    echo "$name: DOES NOT BUILD"
    failed=1
  elif ./blood.out >blood.txt && cmp -s go.txt blood.txt; then
    echo "$name: same, $(wc -l <go.txt) lines"
  else
    diff -a go.txt blood.txt | head -"${N:-20}" || true
    echo "$name: DIFFERENT"
    failed=1
  fi
done
exit $failed
