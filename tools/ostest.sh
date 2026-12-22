#!/usr/bin/env bash
# Runs tools/ostest with Go and translated to Blood, and compares what they print.
#   tools/ostest.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
# One folder for each checkout: several can work at the same time.
name=ostest-$(cksum <<<"$here" | cut -d' ' -f1)
work=$cache/$name
over=$work/overlay/github.com/microsoft/TypeScript/tsc/cmd
mkdir -p "$over"
ln -sfn "$here/ostest" "$over/ostest"
files=$(cd "$here/ostest" && printf '"%s/cmd/ostest/%s": "%s/%s"\n' $(for f in *.go; do echo "$cache/upstream-7.1.2/tsc" "$f" "$PWD" "$f"; done) | paste -sd,)
echo "{\"Replace\": {$files}}" >"$work/overlay.json"
(cd "$cache/upstream-7.1.2/tsc" && go build -overlay "$work/overlay.json" -o "$work/go.out" ./cmd/ostest) &
EXTRA_OVERLAY=$work/overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY} "$here/try.sh" "$name" cmd/ostest.main
wait $!
cd "$cache/try/$name"
grep -q '^ok: check' check.txt || exit 1
PATH=$cache/bin:$HOME/.blood/bin:$PATH blood build app.main ${OPT:---opt 0 --symbols} -o "$work/blood.out"
timeout 60 "$work/go.out" >"$work/go.txt" 2>&1
timeout 60 "$work/blood.out" >"$work/blood.txt" 2>&1 || echo "the Blood program ended with status $?"
diff "$work/go.txt" "$work/blood.txt" && echo "same: $(wc -l <"$work/go.txt") lines"
