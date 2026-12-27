# Working on bloody-tsc

bloody-tsc is the TypeScript 7 compiler in [Blood](https://github.com/anomalyco/blood), made to find out how fast a type checker can get. It must give exactly the answers of `tsc` 7.1.2. Read the relevant parts of [the plan](docs/PLAN.md), [the design](docs/DESIGN.md), [the Blood notes](docs/blood-notes.md) or [the CI notes](docs/ci.md) before changing behavior.

Work in this order: the complete port with every test passing, then speed, then binary size, then the language server and the API.

## Before coding

- State assumptions explicitly. If the request has multiple plausible interpretations, explain the tradeoffs. Stop and ask about any ambiguity that affects the implementation.
- Point out simpler solutions and push back on unnecessary complexity or unsafe choices.
- Define observable success criteria. For multi-step work, give a brief plan pairing each step with its verification. Use judgment for trivial changes.

## Where a change belongs

- Never edit `tsc/gen`. `tools/go2blood` writes it from the pinned Go source, and the next translation overwrites it. Run `tools/translate.sh cmd/tsc.main tsc/gen` and commit the result with the change that caused it.
- Wrong or slow code of one kind everywhere: fix the translator in `tools/go2blood`.
- A part of Go's library that Blood has to do another way: an overlay package in `tools/go2blood/overlay`.
- Memory, strings, slices, maps, threads, files and panics: the runtime in `rt`.
- A faster algorithm or layout in TypeScript's own code: a patch in `patches`, which begins by saying what it changes and why. It must pass Go's tests too.
- What the translator can't do must stop it with a message. It must never write code that silently does something else.

## Keep changes small

- Implement only the requested behavior. Avoid speculative features, single-use abstractions, configuration without a current need and error handling for impossible states.
- Match existing conventions. Leave unrelated code, comments, formatting and pre-existing dead code alone. Mention unrelated issues separately.
- Remove imports, variables and functions your changes make unused. Review the diff and simplify it until every changed line serves the request.

## Stack and dependencies

- Use Blood for the compiler and the runtime, Go for the translator, and Bash or Python's standard library for tools.
- Add no external dependencies. The shipped program is one file that needs only the system's C library.
- `nix develop` has Blood, Clang, Go and all other tools in the pinned versions. Run the commands below in it, or each with `nix develop -c`.
- The versions of TypeScript, Blood and Go are pinned. Changing one is a task of its own.
- Blood is pre-alpha. Work around its bugs and write them down in `docs/blood-notes.md`. Don't open issues or comment in other people's repositories unless asked.
- [ts-rust](https://github.com/pingdotgg/ts-rust) is a good source of ideas. Measure an idea here before keeping it, and name the source where you copy more than the idea.

## Correctness

- The messages and their order, exit codes, emitted files, and the counts of types and instantiations match `tsc` 7.1.2. A faster answer that differs is a bug.
- Never change an expected result, skip a test or loosen a comparison to get a green run. Tests are skipped only where Go skips them, or with a reason in `tools/go2blood/leave-out.txt`.
- Output must not depend on addresses, the order of threads or the number of processors.
- Memory is never checked or freed one object at a time. Whatever outlives a function belongs in the heap, not in its frame.

## Speed and size

- Measure before and after on real projects, with runs of both programs taking turns, and report the processor time, the wall time and the peak memory. A gain smaller than the noise doesn't count.
- Find the cause first: `tools/profile/profile.py` shows where a program built with `--symbols` spends its time, who calls what, and which instruction waits.
- Drop a change that doesn't pay for its complexity.
- Don't tune for the projects that we publish numbers for. Profiles for the compiler come from other projects.

## Verification and CI

- Write high-signal tests for important behavior, regressions and realistic failures. Skip tests that merely restate the implementation. For a bug, reproduce it with a failing test first.
- Run what your change can break, fix what it broke, and repeat until verified. Report what passed and what remains unverified.

| Change | Check |
|---|---|
| Anything in Blood | `blood check`, `blood test` |
| The translator or an overlay | `tools/compare.sh all`: small programs in Go and Blood print the same |
| `tsc/gen` | `tools/ci/smoke.sh out/tsc`, `python3 tools/ci/watch.py out/tsc --restarts` |
| The compiler's behavior or speed | TypeScript's own tests (`tools/suite.py`), then `tools/projects.py out/tsc --emit` |
| Other packages | `tools/gotest.sh PACKAGE`: Go's unit tests, compared with real Go |
| `rt`, for macOS and Windows | `blood build tsc.main --release --emit ir --target aarch64-apple-darwin -o DIR`, and `x86_64-pc-windows-msvc` |

- A build of the compiler takes about 4 GB of memory and a test suite more. Run few at the same time.
- Linux, macOS and Windows must all pass. Treat CI time and cost as design constraints: use Blacksmith runners, cache what is expensive, run jobs side by side and measure before and after. Never save time by dropping a check.

## Git

Commit to `main` and push when something is done and verified. Don't open pull requests. Pull with `--rebase` first, never force-push, and fix a red `main` before anything else.
