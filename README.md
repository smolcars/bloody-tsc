<h1>
  <a name="bloody-tsc"></a>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/wordmark-dark.svg">
    <img src="assets/wordmark.svg" width="320" alt="bloody-tsc">
  </picture>
</h1>

[![CI](https://github.com/smolcars/bloody-tsc/actions/workflows/ci.yml/badge.svg)](https://github.com/smolcars/bloody-tsc/actions/workflows/ci.yml)

**The TypeScript 7 compiler in [Blood](https://github.com/anomalyco/blood), a new programming language.**

It does what `tsc` does and gives the same answers. We made it to find out how fast a type checker can get.

> [!WARNING]
> **This is an experiment. Don't rely on it for real work.** Blood is at a very early stage, most of this code was
> written by a translator and by AI agents, and few people have used it. The official compiler is
> [TypeScript](https://github.com/microsoft/TypeScript). This project has nothing to do with Microsoft.

## Status

| What | Where it stands |
|---|---|
| ✅ **`tsc`** | Checks types and writes `.js`, `.d.ts` and source maps. `--build` and `--watch` work too |
| ✅ **Tests** | All 139,974 of TypeScript's own compiler tests pass on Linux, macOS and Windows. We skip only the 1,729 that TypeScript skips |
| ✅ **Real projects** | Same messages and same files as `tsc` 7.1.2 for VS Code, Sentry, Playwright, TypeORM, Excalidraw, tRPC, T3 Code, TanStack Query and Effect |
| 🚧 **Speed** | About 1.3 times as fast as `tsc`, but 3 times slower than tsc-rs, the fastest one we know. We are working on this now |
| ⏳ **Editor support** | None yet. It comes last |
| ⏳ **Downloads** | None yet, and no npm package. You have to build it |

## Speed

Seconds to check a project, lower is better:

| Project | `tsc` 7.1.2 (Go) | **bloody-tsc** | [tsc-rs](https://github.com/pingdotgg/ts-rust) 0.9.0 (Rust) |
|---|--:|--:|--:|
| VS Code | 5.86 | **4.62** | 1.60 |
| Excalidraw | 0.68 | **0.55** | 0.18 |
| Playwright | 0.57 | **0.43** | 0.16 |
| TypeORM | 0.48 | **0.38** | 0.13 |
| TanStack Query | 0.25 | **0.18** | 0.07 |
| *Memory for VS Code* | *4.6 GB* | ***3.7 GB*** | *2.4 GB* |

<sub>Best of 3 runs on a Ryzen 9 7900X with Linux, December 22, 2026. tsc-rs follows a newer TypeScript, 7.2.0-dev.</sub>

## Try it

You need [Blood](https://github.com/anomalyco/blood) 0.0.19, Clang 16 or later, and about 4 GB of free memory.

```sh
blood build tsc.main --release --lto thin -o out/tsc
out/tsc --noEmit -p path/to/your/project
```

[`tools/pgo.sh`](tools/pgo.sh) builds one that is about 25% faster: it learns from a few real projects which code runs often. That is the one in
the table above.

It takes the same options as `tsc`. If its answer differs from `tsc` 7.1.2, that's a bug:
[tell us](https://github.com/smolcars/bloody-tsc/issues).

## How it works

Nobody retyped the compiler. `tools/go2blood` reads Microsoft's Go code and writes the same program in Blood, about
430,000 lines. It runs on a small runtime that we wrote for it. Then TypeScript's own tests, translated the same way,
check the result.

| Folder | What's in it |
|---|---|
| [`tools/go2blood`](tools/go2blood) | The translator |
| [`rt`](rt) | The runtime: memory, strings, maps, threads, files |
| [`tsc`](tsc) | The compiler. `tsc/gen` is written by the translator, never by hand |
| [`patches`](patches) | What we changed in TypeScript's code to make it faster |
| [`docs`](docs) | The [plan](docs/PLAN.md), the [design](docs/DESIGN.md), [notes on Blood](docs/blood-notes.md) and [CI](docs/ci.md) |

## License

[MIT](LICENSE) for what we wrote. The translated code keeps its own license: Apache 2.0 for TypeScript, BSD for Go's
library. The [notice](NOTICE.md) says which is which.

Created in [T3 Code](https://t3.codes).
