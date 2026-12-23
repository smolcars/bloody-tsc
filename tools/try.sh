#!/usr/bin/env bash
# Translates Go functions into a workspace of their own and checks the result. For work on the translator.
#   tools/try.sh NAME ROOTS [main.blood]     N=5 shows more examples of each error
# With CHECK=no it only translates. It goes on when a part of the program cannot be translated, unless FLAGS has -lenient=false.
# The workspace is ~/.cache/bloody-tsc/try/NAME. To run it: cd there, blood build app.main --opt 0 -o x.out
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export PATH=$cache/bin:$HOME/.blood/bin:$PATH
dir=$cache/try/$1
mkdir -p "$dir/app" "$dir/rt"
rsync -a --delete "$here/../rt/" "$dir/rt/"
printf 'Workspace {\n    members: ["rt", "app"]\n    toolchain: "0.0.19"\n}\n' >"$dir/workspace.blood"
printf 'Package {\n    name: "app"\n    entry: "app.main"\n    deps: [Dep { name: "rt", allow_ffi: true }]\n    ffi: Ffi { symbols: ["rt_call_func0"] }\n}\n' >"$dir/app/package.blood"
cp "${3:-$here/try_main.blood}" "$dir/app/main.blood"
FLAGS="-lenient ${FLAGS:-}" "$here/translate.sh" "$2" "$dir/app/gen"
[ "${CHECK:-yes}" = yes ] || exit 0
cd "$dir"
blood check --all-errors >check.txt 2>&1 || true
python3 -I "$here/errors.py" "${N:-2}" <check.txt
