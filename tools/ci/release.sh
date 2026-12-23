#!/usr/bin/env bash
# Builds out/bloody-tsc.exe with the profile tsc.proftext, and packs it with the licenses into out/release.
#   tools/ci/release.sh linux-x64|macos-arm64|windows-x64 VERSION
set -euo pipefail
cd "$(dirname "$0")/../.."
name=bloody-tsc-$2-$1
case $1 in
  # Apple's compiler has its tools somewhere else.
  macos-*) export LLVM_PROFDATA=$(xcrun -f llvm-profdata) program=bloody-tsc ;;
  windows-*) program=bloody-tsc.exe ;;
  *) program=bloody-tsc ;;
esac
tools/pgo.sh --use tsc.proftext out/bloody-tsc.exe

mkdir -p "out/release/$name"
cp out/bloody-tsc.exe "out/release/$name/$program"
cp -R LICENSE NOTICE.md licenses "out/release/$name/"
cd out/release
case $1 in
  # Not Compress-Archive: it writes backslashes into the names.
  windows-*) "$(cygpath "$SYSTEMROOT")/System32/tar.exe" -acf "$name.zip" "$name" ;;
  *) tar -czf "$name.tar.gz" "$name" ;;
esac
rm -r "$name"
ls -l
