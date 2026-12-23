#!/usr/bin/env bash
# Runs Go programs with Go and, translated, with Blood, and compares what they print (println and
# panics too) and whether they fail.
#   tools/compare.sh NAME...     the programs are tools/go2blood/testdata/NAME/main.go; "all" for each.
#                                A folder in there is a package of its own. With "// PROBLEM text"
#                                at the end of lines, the translation must fail there for these reasons.
#   JOBS=4 OPT="--opt 0"         how many at a time, and how to build
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cache=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}
export PATH=$cache/bin:$HOME/.blood/bin:$PATH
export here cache src=$cache/upstream-7.1.2/tsc

# run PROGRAM: with two arguments, its output and exit code, without the stack trace of a panic
run() {
  local code=0
  timeout 60 "$1" a b >"$1.txt" 2>&1 || code=$?
  sed '/^goroutine [0-9]* \[/,$d; /^$/d' "$1.txt"
  if [ $code != 0 ]; then echo "failed"; fi
}
export -f run

one() {
  set -euo pipefail
  name=$1
  dir=$cache/try/reflect-$name
  over=$dir/overlay/github.com/microsoft/TypeScript/tsc/cmd
  mkdir -p "$over"
  rm -f "$dir/check.txt"
  ln -sfn "$here/go2blood/testdata/$name" "$over/$name"
  (cd "$here/go2blood/testdata/$name" && find . -name '*.go' -printf '%P\n') |
    sed "s|.*|\"$src/cmd/$name/&\": \"$here/go2blood/testdata/$name/&\"|" | paste -sd, | sed 's/.*/{"Replace": {&}}/' >"$dir/overlay.json"
  (cd "$src" && go build -overlay "$dir/overlay.json" -o "$dir/go.out" "./cmd/$name")
  # What stays in the frames of the program's functions: see escapes.sh.
  (cat "$here/go2blood/stays.txt" && cd "$src" && export GOOS=linux GOARCH=mips64le &&
    go build -tags math_big_pure_go,purego -overlay "$dir/overlay.json" -gcflags="./cmd/$name/...=-m -l" -o /dev/null "./cmd/$name" 2>&1 |
    python3 -I "$here/escapes.py" "$(pwd -P)" - - | sed -n "s|^cmd/$name/|$over/$name/|p") >"$dir/stays.txt"
  EXTRA_OVERLAY=$dir/overlay${EXTRA_OVERLAY:+:$EXTRA_OVERLAY} FLAGS="-lenient=false -stays $dir/stays.txt ${FLAGS:-}" "$here/try.sh" "reflect-$name" "cmd/$name.main" >"$dir/try.txt" 2>&1 || true
  # What cannot be translated is marked in the program, and must be reported, all of it.
  marks=$(grep -no '// PROBLEM .*' "$here/go2blood/testdata/$name/main.go" | sed 's|^\([0-9]*\):// PROBLEM \(.*\)|\2 (main.go:\1)|' | sort || true)
  if [ -n "$marks" ]; then
    if diff <(echo "$marks") <(sed -n 's/^ *[0-9]*  \(.*(main.go:[0-9]*)\)$/\1/p' "$dir/try.txt" | sort); then
      echo "$name: same, $(wc -l <<<"$marks") problems"
      return
    fi
    echo "$name: DIFFERENT"
    return 1
  fi
  cd "$dir"
  if ! grep -q '^ok: check' check.txt || ! blood build app.main ${OPT:---opt 0} -o blood.out >build.txt 2>&1; then
    head -"${N:-20}" try.txt
    echo "$name: DOES NOT BUILD, see $dir"
    return 1
  fi
  run ./go.out >go.txt
  run ./blood.out >blood.txt
  if cmp -s go.txt blood.txt; then
    echo "$name: same, $(wc -l <go.txt) lines"
  else
    diff -a go.txt blood.txt | head -"${N:-20}" || true
    echo "$name: DIFFERENT"
    return 1
  fi
}
export -f one

if [ "$*" = all ]; then set -- $(ls "$here/go2blood/testdata"); fi
printf '%s\n' "$@" | xargs -P "${JOBS:-4}" -I{} bash -c 'text=$(one {} 2>&1); code=$?; echo "$text"; exit $code'
