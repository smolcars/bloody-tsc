# CI

`.github/workflows/ci.yml` runs on every push to `main` that changes more than docs, and by hand. Linux x64,
macOS arm64 and Windows x64 run in parallel on Blacksmith, and each one does this:

1. Restore Blood from the cache, or download it and check its SHA-256.
2. `blood check`, `blood test`, then a release build of `tsc`.
3. Compile a small project with the built `tsc` and compare it with what the reference gives (`tools/ci/smoke.sh`).

At the same time, Linux translates TypeScript's compiler tests, and then all three systems build and run them
(`tools/suite.py`).

A run that has started finishes. Of the pushes that wait for it, only the newest one runs.

`tools/ci/blood.sha256` pins the Blood version and the hash of each archive. `tools/ci/install-blood.sh` reads it
and installs into `~/blood-toolchain`. Changing either file starts a new cache.

## Linux needs lld

GNU ld can't link Blood's debug objects ("TLS definition ... mismatches non-TLS reference"), so `blood test`,
`blood build --dev` and `--opt 0` fail without LLVM's linker. The CI image has it. On your own machine, run
`sudo apt install lld`. Without it, `blood test --release` and `blood build --release` still work.

## Rebuild the Windows toolchain

Blood v0.0.19 has no Windows download
([issue 187](https://github.com/anomalyco/blood/issues/187)), so `toolchain-windows.yml` builds it from source: Linux
writes the compiler as LLVM IR, Windows turns that into a first compiler, and Blood then rebuilds itself until two
builds are identical. The result goes into the release `blood-v0.0.19-windows` of this repo.

You only need this for a new Blood version, or if that release is lost:

1. Set `BLOOD_VERSION` and `BLOOD_COMMIT` in `toolchain-windows.yml`, the Linux and macOS lines in
   `tools/ci/blood.sha256`, and `toolchain` in `workspace.blood`. Push.
2. Run `gh workflow run toolchain-windows.yml`. It never overwrites a release: to rebuild the same version, delete
   the old release and its tag first.
3. Copy the new hash from the release's `SHA256SUMS.txt` into `tools/ci/blood.sha256`. Push.

If a new Blood version has its own Windows download, delete that workflow and point `install-blood.sh` at it.
