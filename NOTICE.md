# Notice

The code written for this project is under the [MIT license](LICENSE). The compiler itself is a translation of other
people's work, and that work keeps its own license.

| Where | What it comes from | License |
|---|---|---|
| `tsc/gen`, except the folders below, and `patches` | [TypeScript](https://github.com/microsoft/TypeScript) 7.1.2, Copyright (c) Microsoft Corporation | [Apache 2.0](licenses/TypeScript.txt), with its [notices](licenses/TypeScript-NOTICE.txt) |
| `tsc/gen/fswatch` | TypeScript's file watcher, Copyright (c) Microsoft Corporation, Copyright (c) 2017-present Devon Govett | [MIT](licenses/TypeScript-fswatch.txt) |
| `tsc/gen/go`, except the folder below | Go's standard library and `golang.org/x`, Copyright 2009 The Go Authors | [BSD 3-Clause](licenses/Go.txt) |
| `tsc/gen/go/github_com/zeebo/xxh3` | [xxh3](https://github.com/zeebo/xxh3), Copyright (c) 2012-2014 Yann Collet, Copyright (c) 2019 Jeff Wendling | [BSD 2-Clause](licenses/xxh3.txt) |

**Changes:** `tools/go2blood` translated all of this from Go to Blood. Before that, `patches` changes TypeScript's code,
and `tools/go2blood/overlay` replaces parts of all these packages. A package in the overlay has the license of the one
that it replaces. A program built from this repository contains all of the above.

TypeScript is a trademark of Microsoft. This project isn't made or endorsed by Microsoft, the Go project or Blood.
