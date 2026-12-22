<img src="assets/icon.svg" width="64" height="64" alt="">

# bloody-tsc

The TypeScript 7 compiler, ported to [Blood](https://github.com/anomalyco/blood). An experiment in how fast a type
checker can get.

**Status:** there is no `tsc` to run yet. See the [plan](docs/PLAN.md).

- **Works:** the parser, type checker and output give the same results as the Go compiler on all 13,240 TypeScript
  test files. Source maps aren't compared yet.
- **Next:** files, processes and time in the runtime, then the `tsc` command and TypeScript's own test suite.
- **Later:** popular projects, speed, binary size, then the language server.

It is a translation: `tools/go2blood` turns the pinned Go source into Blood, on top of a small runtime written by hand
in `rt/`. How that works is in the [design](docs/DESIGN.md).

Created in [T3 Code](https://t3.codes).
