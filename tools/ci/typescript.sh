#!/usr/bin/env bash
# Puts TypeScript's source and tests into ~/.cache/bloody-tsc, from ~/typescript.tar if CI has restored that,
# or else from GitHub, and then makes that file for the next time.
# These are 70,000 files. To write them takes 11 s on Windows with its own tar, and up to 44 s with that of Git,
# which actions/cache uses. So the cache holds them as one file.
set -euo pipefail
cache=$HOME/.cache/bloody-tsc
file=$HOME/typescript.tar
tar=tar
if [ "$(uname -o 2>/dev/null)" = Msys ]; then
  tar=$(cygpath "$SYSTEMROOT")/System32/tar.exe
  cache=$(cygpath -w "$cache") file=$(cygpath -w "$file")
fi
mkdir -p "$cache"
if [ -f "$file" ]; then
  "$tar" -xf "$file" -C "$cache"
else
  "$(dirname "$0")/../fetch-upstream.sh" --no-oracle
  "$tar" -cf "$file" --exclude .git -C "$cache" upstream-7.1.2
fi
