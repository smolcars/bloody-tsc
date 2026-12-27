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
- Blood's own store isn't cached: after a change of `rt/`, a check with an old store takes longer than one
  without.

`tools/ci/blood.sha256` pins the Blood version and the hash of each archive. `tools/ci/install-blood.sh` reads it
and installs into `~/blood-toolchain`. Changing either file starts a new cache. `flake.nix` reads the same file, for `nix develop` on
our own computers. CI doesn't use Nix: there is none for Windows, and a release must not need the C library of Nix.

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

The profile of one system fits the others, because Blood gives the same names to functions everywhere. On macOS and Windows
about 1,000 functions are built without it (`stale` in the log), some of them hot, because their LLVM is another version.
With the same gap a build for Linux was as fast as the release.
Text is the only form of a profile that every version of LLVM reads: Apple's is older.
