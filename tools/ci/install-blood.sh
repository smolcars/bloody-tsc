#!/usr/bin/env bash
# Puts the Blood compiler pinned in blood.sha256 into ~/blood-toolchain and on PATH.
# If the folder is already there (CI restores it from the cache), it only sets PATH.
set -euo pipefail

pins=$(cd "$(dirname "$0")" && pwd)/blood.sha256
root=$HOME/blood-toolchain

case "$(uname -s) $(uname -m)" in
  "Linux x86_64") platform=linux-x86_64 bin=$root ;;
  "Darwin arm64") platform=macos-arm64 bin=$root ;;
  MINGW*" x86_64") platform=windows-x86_64 bin=$root/bin ;;
  *) echo "No pinned Blood for $(uname -sm)" >&2; exit 1 ;;
esac

fetch() { curl -fsSL --retry 3 --connect-timeout 10 -O "$1"; }

verify() {
  if command -v sha256sum >/dev/null; then sha256sum -c "$1"; else shasum -a 256 -c "$1"; fi
}

if [ ! -d "$root" ]; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  cd "$tmp"
  grep -- "-$platform\." "$pins" > SHA256SUMS.txt
  archive=$(awk '{ print $2 }' SHA256SUMS.txt)
  version=${archive#blood-}
  version=${version%"-$platform."*}

  if [ "$platform" = windows-x86_64 ]; then
    # Blood has no Windows download, so this comes from toolchain-windows.yml.
    gh release download "blood-v$version-windows" -R "$GITHUB_REPOSITORY" -p "$archive"
    # Unzipping by hand would lose file times that Blood needs to trust its built-in std proofs.
    fetch "https://raw.githubusercontent.com/anomalyco/blood/v$version/tools/install/install.ps1"
    grep ' install\.ps1$' "$pins" > installer.sha256
    verify installer.sha256
    verify SHA256SUMS.txt
    pwsh -NoProfile -File install.ps1 -ArchivePath "$archive" -ChecksumsPath SHA256SUMS.txt \
      -InstallRoot "$(cygpath -w "$root")" -NoPathUpdate -SkipDoctor
  else
    fetch "https://github.com/anomalyco/blood/releases/download/v$version/$archive"
    verify SHA256SUMS.txt
    mkdir unpacked
    tar -xzf "$archive" -C unpacked
    mv unpacked "$root"
  fi
fi

if [ -n "${GITHUB_PATH:-}" ]; then
  if [ "$platform" = windows-x86_64 ]; then
    cygpath -w "$bin" >> "$GITHUB_PATH"
    # Makes Windows give blood.exe its newer heap (the segment heap). The other one is slow with many large blocks:
    # the build of the unit tests takes 119 s with it instead of 70 s.
    MSYS_NO_PATHCONV=1 reg add \
      'HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\blood.exe' \
      /v FrontEndHeapDebugOptions /t REG_DWORD /d 8 /f
  else
    echo "$bin" >> "$GITHUB_PATH"
  fi
fi
"$bin/blood" --version
