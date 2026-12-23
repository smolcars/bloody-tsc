<img src="assets/icon.svg" width="64" height="64" alt="">

# bloody-tsc

The TypeScript 7 compiler, ported to [Blood](https://github.com/anomalyco/blood). An experiment in how fast a type
checker can get.

**Status:** `tsc` works, `--watch` doesn't yet. See the [plan](docs/PLAN.md).

- **Tests:** all 139,974 of TypeScript's compiler tests pass on Linux, macOS and Windows. The same 1,729 are skipped as in
  Go.
- **Popular projects:** the same messages and the same output files as `tsc` 7.1.2 for VS Code, Sentry, Playwright,
  TypeORM, Excalidraw, tRPC, T3 Code, TanStack Query and Effect. `tools/projects.py` compares them.
- **Speed:** about the same as the Go compiler so far. Nothing is tuned yet.
- **Next:** `--watch`, then speed, memory and binary size. The language server comes last.

## Try it

You need [Blood](https://github.com/anomalyco/blood) 0.0.19 and Clang 16 or later.

```sh
blood build tsc.main --release --lto thin -o out/tsc
out/tsc --version
```

## How it works

It is a translation: `tools/go2blood` turns the pinned Go source into Blood, on top of a small runtime written by hand
in `rt/`. How that works is in the [design](docs/DESIGN.md).

Created in [T3 Code](https://t3.codes).
