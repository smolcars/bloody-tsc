#!/usr/bin/env bash
# Builds the compiler the way it is meant to be used, about 25 % faster than a plain release build: first a program that
# counts what it executes, which checks some real projects, and then the real one, for which LLVM knows what runs often.
#   tools/projects-setup.sh trpc t3code effect     once
#   tools/pgo.sh OUT [FLAGS]                       takes 4 minutes
# It learns from projects that we publish no numbers for. LLVM_PROFDATA is the llvm-profdata of Blood's clang, if that
# one isn't beside it.
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(realpath -m "$1"); shift
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
projects=$cache/projects
work=$cache/pgo
clang=$(command -v "${BLOOD_CC:-clang}")
profdata=${LLVM_PROFDATA:-$(dirname "$(realpath "$clang")")/llvm-profdata}
[ -x "$profdata" ] || { echo "no $profdata: set LLVM_PROFDATA" >&2; exit 1; }
for p in trpc t3code effect; do
  [ -e "$projects/$p/.ready" ] || { echo "run tools/projects-setup.sh $p first" >&2; exit 1; }
done

# Both programs are built in this folder: names that Blood gives to functions depend on what its store there has seen
# before, and a profile only fits a program with the same names.
mkdir -p "$work/program"
rm -rf "$work/program/rt" "$work/program/tsc" "$work/raw" "$work/emitted"
cp -R rt tsc workspace.blood "$work/program/"
build() { (cd "$work/program" && blood build tsc.main --release --lto thin "$@"); }

build --pgo "generate=$work/raw" -o "$work/learn"
learn() { # NAME PROJECT CONFIG [OPTIONS]: errors in the project are fine
  local name=$1 dir=$projects/$2 config=$3; shift 3
  # One thread: several would fight over the counters.
  (cd "$dir" && LLVM_PROFILE_FILE="$work/raw/$name.profraw" "$work/learn" -p "$config" --singleThreaded --pretty false \
    --incremental false --composite false "$@" >"$work/$name.txt") || [ $? -le 2 ]
}
emit=(--noEmit false --emitDeclarationOnly false --declaration --sourceMap --outDir "$work/emitted")
learn trpc-server trpc packages/server/tsconfig.json --noEmit &
learn t3-server t3code apps/server/tsconfig.json --noEmit &
learn t3-web t3code apps/web/tsconfig.json --noEmit &
learn effect effect packages/effect/tsconfig.json --declarationMap false "${emit[@]}" &
for job in $(jobs -p); do wait "$job"; done
"$profdata" merge -o "$work/tsc.profdata" "$work"/raw/*.profraw

build --pgo "use=$work/tsc.profdata" -o "$out" "$@"
