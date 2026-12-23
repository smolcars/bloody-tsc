#!/usr/bin/env bash
# Builds a small project with a tsc and compares its messages and all files it writes with what the
# reference tsc gives (smoke/expected.txt).
#   tools/ci/smoke.sh TSC            compares
#   tools/ci/smoke.sh TSC accept     writes expected.txt, with the reference tsc
set -euo pipefail
tsc=$(realpath "$1")
here=$(cd "$(dirname "$0")/smoke" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$here/." "$work"
cd "$work"
rm -f expected.txt
{
  "$tsc" --version
  for command in "-b app --verbose" "-b app" "-p lib --noEmit" "-b app --clean" "-p cut"; do
    echo "== tsc $command"
    code=0
    # --verbose says the time.
    "$tsc" $command --pretty false 2>&1 | sed -E 's/^\[?[0-9]+:[0-9]+:[0-9]+ [AP]M\]? /TIME /' || code=$?
    echo "exit $code"
    find . -path './out/*' -type f | LC_ALL=C sort | while read -r file; do
      echo "-- $file"
      cat "$file"
      echo
    done
  done
} | tr -d '\r' >"$work/result.txt"
if [ "${2:-}" = accept ]; then
  cp result.txt "$here/expected.txt"
else
  diff "$here/expected.txt" result.txt && echo "same: $(wc -l <result.txt) lines"
fi
