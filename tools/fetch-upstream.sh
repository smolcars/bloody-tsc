#!/usr/bin/env bash
# Fetches the pinned TypeScript source and builds the reference tsc.
# Prints the source directory. Everything goes to ${BLOODY_TSC_CACHE:-~/.cache/bloody-tsc}.
set -euo pipefail
commit=715a8bf8d11b6ffac48be74167ea8caefa09e7a7
version=7.1.2
cache="${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}"
src="$cache/upstream-$version"
if [ ! -f "$src/.complete" ]; then
  rm -rf "$src"
  mkdir -p "$src"
  git -C "$src" init -q
  git -C "$src" remote add origin https://github.com/microsoft/TypeScript
  git -C "$src" config core.autocrlf false
  git -C "$src" sparse-checkout set tsc tools
  git -C "$src" fetch -q --depth 1 --filter=blob:none origin "$commit"
  git -C "$src" checkout -q FETCH_HEAD
  touch "$src/.complete"
fi
if [ "${1:-}" != --no-oracle ] && [ ! -x "$cache/oracle-$version/tsc" ]; then
  (cd "$src/tsc" && CGO_ENABLED=0 go build -o "$cache/oracle-$version/tsc" ./cmd/tsc)
fi
echo "$src"
