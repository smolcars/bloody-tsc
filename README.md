<h1>
  <a name="bloody-tsc"></a>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/wordmark-dark.svg">
    <img src="assets/wordmark.svg" width="320" alt="bloody-tsc">
  </picture>
</h1>

[![CI](https://github.com/smolcars/bloody-tsc/actions/workflows/ci.yml/badge.svg)](https://github.com/smolcars/bloody-tsc/actions/workflows/ci.yml)
[![BloodPkg](https://bloodpkg.org/badge/smolcars/bloody-tsc.svg)](https://bloodpkg.org/pkg/smolcars/bloody-tsc/)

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
| ✅ **Downloads** | [For Linux, macOS and Windows](https://github.com/smolcars/bloody-tsc/releases), 17 MB without anything else to install. No npm package yet |
| 🚧 **Speed** | More than twice as fast as `tsc`, but 1.7 times slower than tsc-rs, the fastest one we know |
| ✅ **Editor support** | [The language server](#in-an-editor) and the API server work too. All 4,338 of TypeScript's own editor tests pass |

## Speed

Seconds to check a project, lower is better:

| Project | `tsc` 7.1.2 (Go) | **bloody-tsc** | [tsc-rs](https://github.com/pingdotgg/ts-rust) 0.9.0 (Rust) |
|---|--:|--:|--:|
| VS Code | 6.02 | **2.84** | 1.62 |
| Excalidraw | 0.69 | **0.29** | 0.18 |
| Playwright | 0.58 | **0.25** | 0.17 |
| TypeORM | 0.50 | **0.22** | 0.13 |
| TanStack Query | 0.25 | **0.11** | 0.07 |
| *Memory for VS Code* | *4.6 GB* | ***3.1 GB*** | *2.4 GB* |

<sub>Best of 7 runs on a Ryzen 9 7900X with Linux, December 23, 2026. tsc-rs follows a newer TypeScript, 7.2.0-dev.</sub>

### Language server

Milliseconds until an editor has its answer, lower is better:

| Project | What | `tsc` 7.1.2 (Go) | **bloody-tsc** | tsc-rs 0.9.0 (Rust) |
|---|---|--:|--:|--:|
| VS Code | Start and find a file's errors | 863 | **272** | 604 |
| | Errors after typing | 34 | **21** | 7 |
| | Completion | 29 | **35** | 17 |
| | Find references | 57 | **77** | 43 |
| | *Memory* | *3.7 GB* | ***1.9 GB*** | *1.6 GB* |
| Excalidraw | Start and find a file's errors | 242 | **132** | 101 |
| | Errors after typing | 172 | **99** | 57 |
| | Completion | 12 | **12** | 6 |
| | Find references | 5 | **6** | 3 |
| | *Memory* | *0.4 GB* | ***0.3 GB*** | *0.1 GB* |

<sub>Median of 5 sessions with 40 edits each, measured by [`tools/editor.py`](tools/editor.py) without an editor's own delays, on
the same computer and day. Memory is the most in a session with 300 edits. When our server grows too large, a new one takes
over that shares most of its memory. Windows can't do that, so it needs more there.</sub>

## Try it

On Linux, or on a Mac with `macos-arm64` instead of `linux-x64`:

```sh
curl -L https://github.com/smolcars/bloody-tsc/releases/download/v0.2.3/bloody-tsc-v0.2.3-linux-x64.tar.gz | tar xz
bloody-tsc-v0.2.3-linux-x64/bloody-tsc --noEmit -p path/to/your/project
```

For Windows, unpack `windows-x64.zip` from the [releases](https://github.com/smolcars/bloody-tsc/releases).

- **Linux** needs glibc 2.34 or later and an Intel or AMD processor from about 2015 or later (x86-64-v3).
- **macOS** needs Apple silicon and version 15 or later. It blocks the program if you download it with a browser: use `curl`.
- **Windows** needs the same kind of processor as Linux.

It takes the same options as `tsc`. If its answer differs from `tsc` 7.1.2, that's a bug:
[tell us](https://github.com/smolcars/bloody-tsc/issues).

### In an editor

`bloody-tsc --lsp --stdio` is TypeScript's language server, for any editor that can start one. In Neovim 0.11 or later, with
`bloody-tsc` on your `PATH`:

```lua
vim.lsp.config("bloody-tsc", {
  cmd = { "bloody-tsc", "--lsp", "--stdio" },
  filetypes = { "typescript", "typescriptreact", "javascript", "javascriptreact" },
  root_markers = { "tsconfig.json", "package.json" },
})
vim.lsp.enable("bloody-tsc")
```

### Build it yourself

You need [Blood](https://github.com/anomalyco/blood) 0.0.24, Clang 16 or later, and about 4 GB of free memory. On Linux x64 and
Apple silicon, [Nix](https://nixos.org) gives you both, and all that our tools need, in the right versions: `nix develop`.

```sh
blood build tsc.main --release --lto thin -o out/tsc
```

The downloads are about 25% faster than that. [`tools/pgo.sh`](tools/pgo.sh) builds them: it learns from a few real projects which
code runs often. They are also the ones in the table above.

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
