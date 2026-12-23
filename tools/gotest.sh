#!/usr/bin/env bash
# Runs the unit tests of Go packages, translated to Blood, and compares the verdicts with real Go.
#   tools/gotest.sh                                       all packages in tools/gotest.txt
#   tools/gotest.sh internal/tspath internal/core         one program for these
#   TESTS="TestA TestB" tools/gotest.sh internal/tspath   only these, and shows what they print
# WITHOUT=TestA,TestB leaves tests out of the program: for some that can't be translated yet.
# OPT has the flags of the build: OPT="--opt 0" builds faster and runs much slower. OPT=keep uses the last
# build. MEMORY is what everything may use together (14G). FLAGS_RUN has flags for tools/gotest.py, which
# runs the program. N is the number of examples of each error (2).
# The workspace is ~/.cache/bloody-tsc/try/test-<package>, or test-all: check.txt has the errors of
# blood check, out/ has what the tests printed.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export LC_ALL=C PATH=$cache/bin:$HOME/.blood/bin:$PATH MEMORY=${MEMORY:-14G}
src=$cache/upstream-7.1.2/tsc

# Nothing is freed, so tests can need a lot. The limit protects the rest of the machine. If several
# checkouts share it, the program "heavy" also waits for its turn.
if [ -z "${LIMITED:-}" ]; then
  export LIMITED=1
  heavy=$HOME/.cache/bloody-tsc/bin/heavy
  if [ -x "$heavy" ]; then
    exec "$heavy" "$0" "$@"
  elif systemd-run --user --scope -q true 2>/dev/null; then
    exec systemd-run --user --scope -q -p MemoryMax="$MEMORY" -p MemorySwapMax=0 -p OOMPolicy=continue "$0" "$@"
  fi
fi

case $# in
0) name=test-all && set -- $(grep -v '^#' "$here/gotest.txt") ;;
1) name=test-${1//\//-} ;;
*) name=test-$(cksum <<<"$*" | cut -d' ' -f1) ;;
esac
dir=$cache/try/$name
mkdir -p "$dir"
if [ "${OPT:-}" != keep ]; then
  rm -f "$dir/tests.out"
  packages=$*
  FLAGS="-tests ${packages// /,} ${WITHOUT:+-without $WITHOUT}" "$here/try.sh" "$name" - >"$dir/translate.txt" 2>&1
  if ! grep -q '^ok: check' "$dir/check.txt" ||
    ! (cd "$dir" && blood build app.main ${OPT:---release --lto thin} -o tests.out) >"$dir/build.txt" 2>&1; then
    cat "$dir/translate.txt"
    tail -n 5 "$dir/build.txt" 2>/dev/null
    echo "$name: DOES NOT BUILD"
    exit 1
  fi
fi
if [ -n "${TESTS:-}" ]; then
  cd "$src/$1" && TEST_PACKAGE=$1 exec "$dir/tests.out" $TESTS
fi
exec python3 -I "$here/gotest.py" "$dir" --src "$src" ${FLAGS_RUN:-} "$@"
