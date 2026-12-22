#!/usr/bin/env bash
# Runs the unit tests of Go packages, translated to Blood, and compares the verdicts with real Go.
#   tools/gotest.sh internal/tspath internal/core
#   TESTS="TestA TestB" tools/gotest.sh internal/tspath      only these, and shows what they print
# WITHOUT=TestA,TestB leaves tests out of the program. tools/go2blood/leave-out.txt lists those that can
# never pass: they are left out on both sides. SECONDS_EACH is the time limit of one test (60).
# ONE=1 runs all tests of a package in one process: faster, but a panic ends them all, as in Go.
# JOBS is the number of processes (8). N is the number of examples for each kind of error (2).
# The workspace of a package is ~/.cache/bloody-tsc/try/test-<package>. In it: check.txt has the
# errors of blood check, out/ has what each test printed.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export LC_ALL=C PATH=$cache/bin:$HOME/.blood/bin:$PATH
src=$cache/upstream-7.1.2/tsc
bad=0

# The lines "PASS TestX/sub" of a log of go test -v or of our program.
verdicts() { sed -nE 's/^ *--- (PASS|FAIL|SKIP): ([^ ]+).*/\1 \2/p' "$@" | sort; }

for package in "$@"; do
  name=test-${package//\//-}
  dir=$cache/try/$name
  mkdir -p "$dir"
  rm -rf "$dir/out" "$dir/tests.out"
  mkdir -p "$dir/out"
  never=$(sed -nE "s|^$package +([^ ]+).*|\1|p" "$here/go2blood/leave-out.txt" | paste -sd,)
  without=${WITHOUT:-}${never:+${WITHOUT:+,}$never}
  # Real Go, at the same time.
  (cd "$src" && go test -count=1 -v "./$package" >"$dir/go.log" 2>&1) &
  FLAGS="-tests $package ${without:+-without $without}" "$here/try.sh" "$name" - >"$dir/translate.txt" 2>&1
  cat "$dir/translate.txt"
  cd "$dir"
  if ! grep -q '^ok: check' check.txt || ! blood build app.main ${OPT:---opt 0} -o tests.out >build.txt 2>&1; then
    tail -5 build.txt 2>/dev/null
    echo "$package: DOES NOT BUILD"
    wait
    bad=1
    continue
  fi
  cd "$src/$package"
  if [ -n "${TESTS:-}" ]; then
    "$dir/tests.out" $TESTS
    wait
    continue
  fi
  if [ -n "${ONE:-}" ]; then
    timeout "${SECONDS_EACH:-60}" "$dir/tests.out" >"$dir/out/all.txt" 2>&1 || echo "status $?" >>"$dir/out/all.txt"
  else
    "$dir/tests.out" list | xargs -P "${JOBS:-8}" -I{} bash -c '
    timeout "$2" "$1/tests.out" "$0" >"$1/out/$0.txt" 2>&1
    code=$?
    if ! grep -qE "^--- (PASS|FAIL|SKIP): $0$" "$1/out/$0.txt"; then
      [ $code = 124 ] && echo "timeout" >>"$1/out/$0.txt"
      echo "--- FAIL: $0" >>"$1/out/$0.txt"
    fi' {} "$dir" "${SECONDS_EACH:-60}"
  fi
  wait
  cd "$dir"
  verdicts go.log | grep -vE " (${never//,/|}${never:+|}-)(/|$)" >go.txt
  verdicts out/*.txt >blood.txt
  # What the tests that failed print.
  [ -n "${ONE:-}" ] && grep -v '^=== RUN\|^--- PASS\|^--- SKIP\|^PASS$\|^FAIL$' out/all.txt | head -"${LINES_EACH:-40}" | cut -c1-300
  grep -h '^FAIL [^/]*$' blood.txt | while read -r _ test; do
    [ -n "${ONE:-}" ] && continue
    echo "FAIL $test"
    grep -v '^=== RUN\|^--- PASS\|^PASS$\|^FAIL$' "out/$test.txt" | head -"${LINES_EACH:-6}" | cut -c1-300 | sed 's/^/    /'
  done
  count() { grep -c "^$1" "$2" || true; }
  echo "$package: Blood $(count PASS blood.txt) pass, $(count FAIL blood.txt) fail, $(count SKIP blood.txt) skip." \
    "Go $(count PASS go.txt) pass, $(count FAIL go.txt) fail, $(count SKIP go.txt) skip." \
    "$(comm -3 go.txt blood.txt | wc -l) lines differ$(cmp -s go.txt blood.txt && echo ': same')${never:+. Left out: $never}"
  cmp -s go.txt blood.txt || bad=1
done
exit $bad
