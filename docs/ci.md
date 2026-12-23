# CI

`.github/workflows/ci.yml` runs on every push to `main` that changes more than docs, and by hand. All jobs start at
once, on Blacksmith's machines with Linux x64, macOS arm64 and Windows x64:

- **The compiler**, on each system: `blood check`, `blood test`, and a release build of `tsc` from `tsc/gen`. Then
  `tools/ci/smoke.sh` compiles a small project with it and compares messages and files with what Go's `tsc` gives, and
  `tools/ci/watch.py` changes files while `--watch` and `--build --watch` run. `tools/ci/server.py` edits a file in the
  language server until the server has been replaced several times.
- **Translate**, on Linux: translates TypeScript's tests to Blood (`tools/ci/translate.sh`), once for all systems. It
  fails if `tsc/gen` isn't what the translator writes now.
- **Compiler tests**, on each system: TypeScript's own 140,000 compiler tests, in 100 processes (`tools/suite.py`).
- **Unit tests**, on each system: Go's tests of the packages in `tools/gotest.txt`, all in one program (`tools/gotest.py`).
- **Editor tests**, on each system: TypeScript's 4,746 tests of the language server, run in the same way.

A test passes if it has the verdict that real Go gives. CI doesn't run Go: `tools/suite.txt` and
`tools/gotest-verdicts.txt` have hashes of its verdicts. The second one comes from runs of Go on all three systems. Only a
new version of TypeScript needs that again: see `tools/ci/verdicts.py`.

A run that has started finishes. Of the pushes that wait for it, only the newest one runs.

## Why it is fast

- The test jobs don't wait for the translation before they start. They start and install Blood meanwhile, and
  then wait for the file (`tools/ci/wait-for-tests.sh`).
- The cache has TypeScript's source and tests as one file, because Windows takes long to write 70,000 files with the tar
  that `actions/cache` uses. It is unpacked while the program is built (`tools/ci/typescript.sh`).
- On Windows, Blood gets the newer heap of the system (`tools/ci/install-blood.sh`): see [the Blood notes](blood-notes.md).
- Each program is built in the way that is fastest together with its tests: with ThinLTO for the compiler tests, and
  without for the others.
- Every process of the compiler tests first reads all 13,000 test files, so there are only as many as needed.
- Blood's own store (`.blood`) isn't cached: after a change of `rt/`, a check with an old store takes longer than one
  without.

`tools/ci/blood.sha256` pins the Blood version and the hash of each archive. `tools/ci/install-blood.sh` reads it
and installs into `~/blood-toolchain`. Changing either file starts a new cache.

## Release

`.github/workflows/release.yml` builds the programs that people download. To publish a version, tag a commit of `main` for
which CI is green:

```sh
git tag v0.3.0 && git push origin v0.3.0
```

It takes about ten minutes:

1. **Learn what runs often**, on Linux: `tools/pgo.sh --learn` checks three real projects with a program that counts what
   it executes. The profile is cached until the compiler changes.
2. **Build**, on each system: `tools/ci/release.sh` builds with that profile and packs the program with the licenses. The same
   small tests as in CI run on the result.
3. **Publish**, only for a tag: a GitHub release with the three archives and their SHA-256 hashes.

`gh workflow run release.yml` does the first two steps only. The archives are then artifacts of the run.

The profile of one system fits the others, because Blood gives the same names to functions everywhere, as long as each build
starts in a folder without `.blood`. On macOS and Windows about 1,000 functions are built without it (`stale` in the log),
some of them hot, because their LLVM is another version. With the same gap a build for Linux was as fast as the release.
Text is the only form of a profile that every version of LLVM reads: Apple's is older.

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
