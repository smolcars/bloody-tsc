#!/usr/bin/env bash
# Compares the translated compiler with the Go one, part by part.
#   tools/parity.sh build           builds both
#   tools/parity.sh parse FILES [all]   parses the files named in FILES with both; with "all" prints the trees
#   tools/parity.sh check FILES [all]   type-checks each file with both; with "all" prints the errors
#   tools/parity.sh emit FILES [all]    compiles each file with both
#   tools/parity.sh project FILES       type-checks all files as one program; project-threads with many threads
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
src=$cache/upstream-7.1.2/tsc
work=$cache/parity
if [ "$1" = build ]; then
  over=$work/overlay/github.com/microsoft/TypeScript/tsc/internal
  mkdir -p "$over"
  ln -sfn "$here/parity" "$over/parity"
  printf '{"Replace": {"%s": "%s", "%s": "%s", "%s": "%s"}}\n' "$src/internal/parity/parity.go" "$here/parity/parity.go" \
    "$src/internal/parity/check.go" "$here/parity/check.go" "$src/cmd/parity/main.go" "$here/parity/run/main.go" >"$work/overlay.json"
  (cd "$src" && go build -overlay "$work/overlay.json" -o "$work/go.out" ./cmd/parity) &
  EXTRA_OVERLAY=$work/overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY} "$here/try.sh" parity 'internal/parity.*' "$here/parity/main.blood"
  wait $!
  cd "$cache/try/parity"
  rm -f "$work/blood.out"
  grep -q '^ok: check' check.txt || exit 1
  PATH=$cache/bin:$HOME/.blood/bin:$PATH blood build app.main ${OPT:---opt 0 --symbols} -o "$work/blood.out"
  exit
fi
"$work/go.out" "$@" >"$work/go.txt"
"$work/blood.out" "$@" >"$work/blood.txt" || echo "the Blood program failed"
if cmp -s "$work/go.txt" "$work/blood.txt"; then
  echo "same: $(wc -l <"$work/go.txt") lines"
else
  diff "$work/go.txt" "$work/blood.txt" | head -"${N:-20}"
  exit 1
fi
