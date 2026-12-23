# Plan

Port the TypeScript 7 compiler (`tsc`) to [Blood](https://github.com/anomalyco/blood), pass its whole test
suite, then find out how fast and how small it can get.

| Pin | Version |
|---|---|
| TypeScript | 7.1.2, commit `715a8bf8d11b6ffac48be74167ea8caefa09e7a7`, Go source under `tsc/` |
| Blood | v0.0.19 |
| Reference `tsc` | built from that commit with Go 1.27 |

No other dependencies. `blood` needs Clang to link.

## Approach: translate the Go code, don't retype it

The compiler part of TypeScript 7 is 217,635 lines of typed Go. Most of it can be translated by a program that
knows Go's types, so we write that program (`tools/go2blood`, in Go, on `go/types`). It turns the pinned source
into Blood with a memory layout designed for Blood.

- A translator makes the same choice every time. Its mistakes show up everywhere at once and get fixed once.
- Go's own unit tests and its baseline test runner go through it too, so the port runs upstream's tests itself.
- What doesn't translate well is written by hand in Blood: the runtime, threads, files, and hot paths.

While we port, generated code is never edited. We fix the translator, or replace a function in `overrides/`.
Once all tests pass, the generated code becomes ordinary source and is tuned by hand.

Ideas borrowed from [ts-rust](https://github.com/pingdotgg/ts-rust): 32-bit handles into one heap, interned names,
memory freed by owner instead of by object, and later one type store shared by all threads.

## Memory layout

Tested on Blood v0.0.19 before writing this: reading a field through a handle compiles to one load.

| Go | Blood |
|---|---|
| `*T` | 4-byte handle into a heap at a fixed address, in 8-byte units (32 GiB). Handle 0 is nil |
| `string` | 8 bytes: offset and length. Literals are copied into the heap at startup, so each is a constant |
| `[]T` | 16 bytes: offset, length, capacity |
| `map[K]V` | handle to a runtime hash table that iterates in insertion order |
| `func` | number of the function plus a handle to its captured variables, called through a generated `match` |
| interface | type number plus data, called through a generated `match` |
| generics | one copy per set of types |
| `int` arithmetic | wraps, as in Go |

Allocation is a pointer bump per thread. Checker threads get large stacks, because the checker recurses deeply.

## Milestones

Each one ends with its check passing on Linux, macOS and Windows, then a review by Astra and Gemini. All are done since
December 23, 2026. For number 8, [the design](DESIGN.md#speed) says how far we are from ts-rust and why.

| # | Milestone | Done when |
|---|---|---|
| 0 | Repo, pins, reference `tsc`, CI | A hello-world build is tested on all three systems |
| 1 | Runtime and translator, on the small packages | Go's unit tests for those packages pass in Blood |
| 2 | Scanner, parser, AST | The syntax tree of every test case matches Go's |
| 3 | Binder, options, module resolution, program | The file list and the syntax and option errors match Go's |
| 4 | Checker | All `.errors.txt`, `.types` and `.symbols` baselines match |
| 5 | Output | All `.js`, `.d.ts` and `.map` baselines match |
| 6 | `tsc` command | All `tsc`, `--build`, `--watch` and config baselines match. **The port is complete** |
| 7 | Real projects | Popular TypeScript repos give the same output and exit code as the reference |
| 8 | Speed | Faster than ts-rust and ts-rattle, or we know what stops us. No test may break |
| 9 | Size | Smallest binary that costs no measurable speed |
| 10 | Language server and API | Fourslash, LSP and API tests pass |

The suite has 13,215 compiler and conformance cases and about 48,700 baseline files for milestones 4 to 6.
A baseline passes when it is the same byte for byte. Nothing is skipped silently: a case that can't run is listed
with its reason.

## Speed

Measured against `tsc` 7.1.2, ts-rust and ts-rattle on the same machine and projects, with interleaved runs.

1. Profile first. Likely costs: allocation, hash tables, string compares, type relations.
2. Shrink hot objects: nodes, symbols, types.
3. Parse and bind in parallel, and hand out files as threads get free.
4. Share one type store between checker threads, with the default mode kept as the reference.
5. Profile-guided and link-time optimization.

## CI

- Blacksmith runners: Linux x64, macOS arm64, Windows x64. Blood's compiler doesn't run on Intel Macs.
- Blood has no Windows download yet. We build it once from source and keep the archive as a release asset.
- Tests are split into shards that run in parallel. Aim: under 3 minutes per push.

## Risks

- **Blood is pre-alpha.** We pin it, work around compiler bugs, and list them in `docs/blood-notes.md`.
- **No garbage collector.** Go's temporary garbage would pile up. We measure early, then free by owner and by scope.
- **Raw heap access is unchecked.** Test builds check handles, bounds and types.
