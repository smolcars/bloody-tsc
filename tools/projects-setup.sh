#!/usr/bin/env bash
# Fetches the projects of projects.txt with their dependencies into ~/.cache/bloody-tsc/projects.
#   tools/projects-setup.sh [NAME...]      default: all
# No install script of a package runs. What is there already stays.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=${BLOODY_TSC_CACHE:-$HOME/.cache/bloody-tsc}/projects
mkdir -p "$work/logs"
export COREPACK_ENABLE_DOWNLOAD_PROMPT=0 CI=1

get() { # name url commit
  local dir=$work/$1
  [ -e "$dir/.ready" ] && { echo "$1: ready"; return; }
  if [ ! -d "$dir/.git" ]; then
    git init -q "$dir" && git -C "$dir" fetch -q --depth 1 "$2" "$3" && git -C "$dir" checkout -q FETCH_HEAD || return 1
  fi
  cd "$dir"
  if [ -f pnpm-lock.yaml ]; then corepack pnpm install --frozen-lockfile --ignore-scripts
  elif [ -f yarn.lock ]; then corepack yarn install --frozen-lockfile --ignore-scripts
  else npm ci --ignore-scripts --no-audit --no-fund
  fi || return 1
  case $1 in
    # Its postinstall puts the types of Electron into node_modules.
    vscode) (mkdir -p "$work/electron" && cd "$work/electron" && echo '{ "private": true }' >package.json &&
      npm i -q --ignore-scripts --no-audit --no-fund electron@43.7.7) && cp -R "$work/electron/node_modules/electron" node_modules/ ;;
    # Its build writes sources that the checked files import.
    playwright) node utils/generate_injected.js ;;
    # TypeScript 7 has no baseUrl and no moduleResolution node.
    excalidraw) grep -v '"baseUrl"' tsconfig.json >tsconfig.bench.json ;;
    typeorm) echo '{ "extends": "./tsconfig.json", "compilerOptions": { "module": "nodenext", "moduleResolution": "nodenext" } }' \
      >packages/typeorm/tsconfig.bench.json ;;
  esac || return 1
  touch .ready
  echo "$1: ready"
}

grep -v '^#' "$here/projects.txt" | while read -r name url commit; do
  [ $# = 0 ] || [[ " $* " == *" $name "* ]] || continue
  echo "$name $url $commit"
done | xargs -P 4 -L 1 bash -c "$(declare -f get); work='$work'; get \"\$@\" >\"\$work/logs/\$1.log\" 2>&1 </dev/null && echo \"\$1: ready\" || echo \"\$1: FAILED, see \$work/logs/\$1.log\"" _
