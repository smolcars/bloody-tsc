#!/usr/bin/env bash
# Translates what CI tests, at the same time: TypeScript's compiler tests, its editor tests, and the unit tests of the
# packages in gotest.txt. Packs them into the given file. Also translates tsc, to ~/.cache/bloody-tsc/try/tsc.
set -euo pipefail
tools=$(cd "$(dirname "$0")/.." && pwd)
cache=$HOME/.cache/bloody-tsc
export CHECK=no # the builds check
(cd "$cache/upstream-7.1.2/tsc" && go mod download) &
(cd "$tools/go2blood" && go build -o /dev/null .)
"$tools/source.sh" # once, not in each of the four
wait $!

packages=$(grep -v '^#' "$tools/gotest.txt" | paste -sd,)
FLAGS="-lenient=false -tests internal/testrunner" "$tools/try.sh" suite - >suite.log 2>&1 &
suite=$!
FLAGS="-lenient=false -tests $packages" "$tools/try.sh" packages - >packages.log 2>&1 &
units=$!
FLAGS="-lenient=false -tests internal/fourslash/tests" "$tools/try.sh" editor - >editor.log 2>&1 &
editor=$!
"$tools/translate.sh" cmd/tsc.main "$cache/try/tsc" >tsc.log 2>&1 &
tsc=$!
failed=
for job in suite:$suite packages:$units editor:$editor tsc:$tsc; do
  wait "${job#*:}" || failed="$failed ${job%:*}"
  echo "== ${job%:*}" && cat "${job%:*}.log"
done
[ -z "$failed" ] || { echo "Can't translate:$failed" >&2; exit 1; }

tar -czf "$1" -C "$cache/try" suite packages editor
