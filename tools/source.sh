#!/usr/bin/env bash
# Prints the folder of the Go source that we translate: TypeScript's, with patches/*.patch applied. Makes it
# first if it isn't there. TypeScript's own copy (tools/fetch-upstream.sh) stays as it is.
set -euo pipefail
shopt -s nullglob
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
upstream=$cache/upstream-7.1.2/tsc
patches=("$here"/../patches/*.patch)
hash=$(cat /dev/null "${patches[@]}" | cksum | cut -d' ' -f1)
dir=$cache/source-7.1.2-$hash
if [ ! -d "$dir" ]; then
  new=$dir.$$
  mkdir -p "$new/tsc"
  for name in "$upstream"/*; do
    # 50,000 files that no patch changes.
    if [ "$(basename "$name")" = testdata ]; then ln -s "$name" "$new/tsc/"; else cp -R "$name" "$new/tsc/"; fi
  done
  for patch in "${patches[@]}"; do patch --quiet --strip=1 --fuzz=0 --directory="$new/tsc" <"$patch" >&2; done
  mv -T "$new" "$dir" 2>/dev/null || rm -rf "$new" # somebody else was faster
fi
echo "$dir/tsc"
