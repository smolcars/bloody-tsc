#!/usr/bin/env bash
# Runs the compiler's own test suite (TestLocal of internal/testrunner: 13,215 programs with their
# expected errors, types and output), translated to Blood, and compares every verdict with real Go.
#   tools/testrunner.sh            all tests
#   tools/testrunner.sh async      only the files whose names start so
#   JOBS=12 MEMORY=14G             processes at a time, and how much memory all of them may use together
#   OPT="--opt 0"                  flags for the build; OPT=keep uses the last build
# Fails if any verdict differs or is missing. The workspace is ~/.cache/bloody-tsc/try/testrunner. In it:
# expected.txt and blood.txt have the verdicts, diff.txt what differs, out/ what each process printed.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export LC_ALL=C PATH=$cache/bin:$HOME/.blood/bin:$PATH
export src=$cache/upstream-7.1.2/tsc dir=$cache/try/testrunner shards=120 start=${1:-}
mkdir -p "$dir"

# Nothing is freed yet, and a few tests need several GB. The limit protects the rest of the machine.
if [ -z "${LIMITED:-}" ] && systemd-run --user --scope -q true 2>/dev/null; then
  LIMITED=1 exec systemd-run --user --scope -q -p MemoryMax="${MEMORY:-14G}" -p MemorySwapMax=0 -p OOMPolicy=continue "$0" "$@"
fi

if [ "${OPT:-}" != keep ]; then
  FLAGS="-tests internal/testrunner" "$here/try.sh" testrunner - | tail -3
  (cd "$dir" && blood build app.main ${OPT:-} -o tests.out >build.txt 2>&1) || { tail -5 "$dir/build.txt"; exit 1; }
fi

# root NAME: a source tree in which only testdata/baselines/local is its own, because the tests write there
root() {
  local to=$dir/roots/$1
  mkdir -p "$to/testdata/baselines/local"
  ln -sfn "$src"/{go.mod,internal,cmd} "$to/"
  ln -sfn "$src"/testdata/{tests,fixtures} "$to/testdata/"
  ln -sfn "$src/testdata/baselines/reference" "$to/testdata/baselines/"
  echo "$to"
}
shard() {
  cd "$src/internal/testrunner"
  local code=0
  TSC_ROOT=$(root "$1") TEST_SHARD=$1/$shards timeout 300 "$dir/tests.out" -test.run "TestLocal/^$start" TestLocal >"$dir/out/$1.txt" 2>&1 || code=$?
  # 1: a test failed, which its verdict says. Anything else ended the process too early.
  if [ $code -gt 1 ]; then echo "$1" >>"$dir/ended.txt"; fi
}
export -f root shard
# The lines "PASS TestLocal/x.ts/errors" of logs.
verdicts() { sed -nE 's/^ *--- (PASS|FAIL|SKIP): (TestLocal\/.*)/\1 \2/p' "$@" | sed -E 's/ \([0-9.]+s\)$//' | sort; }

# What Go says never changes.
if [ ! -s "$dir/go.txt" ]; then
  paths=internal/repo/paths.go
  printf '{"Replace": {"%s": "%s"}}\n' "$src/$paths" "$here/go2blood/overlay/github.com/microsoft/TypeScript/tsc/$paths" >"$dir/overlay.json"
  (cd "$src" && go test -c -overlay "$dir/overlay.json" -o "$dir/go.out" ./internal/testrunner)
  (cd "$src/internal/testrunner" && TSC_ROOT=$(root go) GOMAXPROCS=${JOBS:-12} "$dir/go.out" -test.v -test.run '^TestLocal$' >"$dir/go.log" 2>&1) || true
  verdicts "$dir/go.log" >"$dir/go.txt"
fi

rm -rf "$dir/out" "$dir/ended.txt"
mkdir -p "$dir/out"
began=$SECONDS
seq 0 $((shards - 1)) | xargs -P "${JOBS:-12}" -I{} bash -c 'shard {}' 2>/dev/null
if [ -e "$dir/ended.txt" ]; then
  again=$(sort -n "$dir/ended.txt" | paste -sd' ')
  # Out of memory, perhaps. Not when most ended: that is something else.
  if [ "$(wc -l <"$dir/ended.txt")" -lt 20 ]; then
    echo "ended early, again one at a time: $again"
    rm "$dir/ended.txt"
    for i in $again; do shard "$i"; done
  fi
  if [ -e "$dir/ended.txt" ]; then
    echo "$(wc -l <"$dir/ended.txt") of $shards processes ended early, for example:"
    for i in $(head -3 "$dir/ended.txt"); do echo "out/$i.txt: $(tail -4 "$dir/out/$i.txt" | cut -c1-200)"; done
  fi
fi
verdicts "$dir"/out/*.txt >"$dir/blood.txt"
awk -v s=" TestLocal/$start" 'index($0, s)' "$dir/go.txt" >"$dir/expected.txt"
diff "$dir/expected.txt" "$dir/blood.txt" >"$dir/diff.txt" || true
head -"${LINES_EACH:-20}" "$dir/diff.txt" | cut -c1-200
count() { cut -d' ' -f1 "$1" | uniq -c | awk '{ printf "%s %s ", $1, tolower($2) }'; }
echo "Go: $(count "$dir/expected.txt")"
echo "Blood: $(count "$dir/blood.txt")in $((SECONDS - began)) s"
if [ -s "$dir/diff.txt" ] || [ ! -s "$dir/expected.txt" ]; then
  echo "$(grep -c '^[<>]' "$dir/diff.txt") lines differ"
  exit 1
fi
echo same
