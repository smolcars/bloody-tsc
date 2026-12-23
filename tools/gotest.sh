#!/usr/bin/env bash
# Runs the unit tests of Go packages, translated to Blood, and compares the verdicts with real Go.
#   tools/gotest.sh                                       all packages in tools/gotest.txt
#   tools/gotest.sh internal/tspath internal/core
#   TESTS="TestA TestB" tools/gotest.sh internal/tspath   only these, and shows what they print
# WITHOUT=TestA,TestB leaves tests out of the program. tools/go2blood/leave-out.txt lists those that can
# never pass: they are left out on both sides. SECONDS_EACH is the time limit of a process (60).
# PKGS is the number of packages at the same time (4), JOBS the number of test processes for each (6),
# BATCH the number of tests in one process (20), MEMORY what everything may use together (14G).
# OPT has the flags of the build: OPT="--opt 0" builds faster and runs much slower.
# The workspace of a package is ~/.cache/bloody-tsc/try/test-<package>. In it: check.txt has the
# errors of blood check, out/ has what the tests printed. N is the number of examples of each error (2).
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export LC_ALL=C PATH=$cache/bin:$HOME/.blood/bin:$PATH
src=$cache/upstream-7.1.2/tsc

# Nothing is freed, so tests can need a lot. The limit protects the rest of the machine.
if [ -z "${LIMITED:-}" ]; then
  export LIMITED=1
  if systemd-run --user --scope -q true 2>/dev/null; then
    exec systemd-run --user --scope -q -p MemoryMax="${MEMORY:-14G}" -p MemorySwapMax=0 -p OOMPolicy=continue "$0" "$@"
  fi
fi

[ $# -gt 0 ] || set -- $(grep -v '^#' "$here/gotest.txt")
if [ $# -gt 1 ]; then
  logs=$(mktemp -d)
  trap 'rm -rf "$logs"' EXIT
  export here logs
  printf '%s\n' "$@" | xargs -P "${PKGS:-4}" -I{} bash -c '
    log=$logs/${0//\//-}
    "$here/gotest.sh" "$0" >"$log" 2>&1 && tail -n 1 "$log" || { head -n 60 "$log"; exit 1; }' {}
  exit $?
fi

package=$1
name=test-${package//\//-}
export dir=$cache/try/$name limit=${SECONDS_EACH:-60}
rm -rf "$dir/out" "$dir/tests.out"
mkdir -p "$dir/out"
never=$(sed -nE "s|^$package +([^ ]+).*|\1|p" "$here/go2blood/leave-out.txt" | paste -sd,)
without=${WITHOUT:-}${never:+${WITHOUT:+,}$never}

# Real Go, at the same time.
(cd "$src" && go test -count=1 -v "./$package" >"$dir/go.log" 2>&1) &
FLAGS="-tests $package ${without:+-without $without}" "$here/try.sh" "$name" - >"$dir/translate.txt" 2>&1
cd "$dir"
if ! grep -q '^ok: check' check.txt || ! blood build app.main ${OPT:---release --lto thin} -o tests.out >build.txt 2>&1; then
  cat translate.txt
  tail -n 5 build.txt 2>/dev/null
  echo "$package: DOES NOT BUILD"
  wait
  exit 1
fi
cd "$src/$package"
if [ -n "${TESTS:-}" ]; then
  "$dir/tests.out" $TESTS
  wait
  exit
fi

# The lines "PASS TestX/sub" of a log of go test -v or of our program.
verdicts() { sed -nE 's/^ *--- (PASS|FAIL|SKIP): ([^ ]+).*/\1 \2/p' "$@" | sort -u; }

# First many tests in one process. A panic or the time limit ends it: the tests that it did not get to
# run again, each alone.
"$dir/tests.out" list | sort >"$dir/list.txt"
xargs -P "${JOBS:-6}" -n "${BATCH:-20}" bash -c '
  timeout "$limit" "$dir/tests.out" "$@" >"$dir/out/from-$1.txt" 2>&1' _ <"$dir/list.txt" 2>/dev/null
verdicts "$dir"/out/*.txt | sed -nE 's/^[A-Z]+ ([^/]+)$/\1/p' | sort | comm -13 - "$dir/list.txt" >"$dir/again.txt"
xargs -r -P "${JOBS:-6}" -n 1 bash -c '
  out=$dir/out/$1.txt
  timeout "$limit" "$dir/tests.out" "$1" >"$out" 2>&1
  [ $? = 124 ] && echo "timeout" >>"$out"
  grep -qE "^--- (PASS|FAIL|SKIP): $1$" "$out" || echo "--- FAIL: $1" >>"$out"' _ <"$dir/again.txt" 2>/dev/null
wait

cd "$dir"
verdicts go.log | grep -vE " (${never//,/|}${never:+|}-)(/|$)" >go.txt
verdicts out/*.txt >blood.txt
# What the tests that failed print.
grep -h '^FAIL [^/]*$' blood.txt | while read -r _ test; do
  echo "FAIL $test"
  log=out/$test.txt
  [ -e "$log" ] || log=$(grep -lx -- "--- FAIL: $test" out/from-*.txt | head -n 1)
  awk -v t="$test" '$0 ~ "^=== RUN +" t "$" { on = 1 } on; $0 == "--- FAIL: " t { on = 0 }' "$log" |
    grep -vE '^=== RUN|^ *--- PASS|^PASS$|^FAIL$' | head -n "${LINES_EACH:-6}" | cut -c1-300 | sed 's/^/    /'
done
count() { grep -c "^$1" "$2" || true; }
echo "$package: Blood $(count PASS blood.txt) pass, $(count FAIL blood.txt) fail, $(count SKIP blood.txt) skip." \
  "Go $(count PASS go.txt) pass, $(count FAIL go.txt) fail, $(count SKIP go.txt) skip." \
  "$(comm -3 go.txt blood.txt | wc -l) lines differ$(cmp -s go.txt blood.txt && echo ': same')${never:+. Left out: $never}"
[ -s go.txt ] && cmp -s go.txt blood.txt
