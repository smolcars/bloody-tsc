#!/usr/bin/env bash
# Translates Go functions, and all that they need, to Blood.
#   tools/translate.sh cmd/tsc.main tsc/gen
#   tools/translate.sh 'internal/tspath.*,internal/core.*' OUT [more flags of go2blood]
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
roots=$1 out=$(realpath -m "$2")
shift 2
mkdir -p "$cache/bin"
(cd "$here/go2blood" && go build -o "$cache/bin/go2blood" .)
exec "$cache/bin/go2blood" -src "$cache/upstream-7.1.2/tsc" -overlay "$here/go2blood/overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY}" \
  -skip "$here/go2blood/skip.txt" -roots "$roots" -out "$out" "$@"
