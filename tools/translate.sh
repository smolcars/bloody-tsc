#!/usr/bin/env bash
# Translates Go functions, and all that they need, to Blood.
#   tools/translate.sh cmd/tsc.main tsc/gen
#   tools/translate.sh 'internal/tspath.*,internal/core.*' OUT [more flags of go2blood, also in FLAGS]
# SERVERS=1 keeps the language server (tsc --lsp) and the API server (tsc --api), which make tsc a third larger.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
roots=$1 out=$(realpath -m "$2")
shift 2
mkdir -p "$cache/bin"
# One program for each checkout: several can work at the same time.
tool=$cache/bin/go2blood-$(cksum <<<"$here" | cut -d' ' -f1)
# Built beside it and then moved: another translation may be running the old one right now.
(cd "$here/go2blood" && go build -o "$tool.$$" . && mv "$tool.$$" "$tool")
overlay=$here/go2blood/overlay
[[ -n ${SERVERS:-} || " ${FLAGS:-}" == *" -tests"* ]] || overlay+=:$here/go2blood/no-servers
src=$("$here/source.sh")
exec "$tool" -src "$src" -overlay "$overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY}" \
  -skip "$here/go2blood/skip.txt" -stays "$here/go2blood/stays.txt" -roots "$roots" -out "$out" ${FLAGS:-} "$@"
