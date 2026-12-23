#!/usr/bin/env python3
"""Writes tools/gotest-verdicts.txt: hashes of what real Go says about the tests of the packages in tools/gotest.txt,
and about the editor tests.
  tools/ci/verdicts.py LINUX MACOS WINDOWS >tools/gotest-verdicts.txt
Each argument is what this printed on that system, in the folder tsc of TypeScript's source:
  go test -count=1 -v $(grep -v '^#' tools/gotest.txt | sed 's|^|./|') ./internal/fourslash/tests
A new version of TypeScript needs that again, and so do the packages where a patch adds a test. If a test of Go fails by chance, append another run to the file.
Without the tests in go2blood/leave-out.txt, and without those that Go only builds for macOS or Windows: the translation
has the tests of Linux on every system."""
import pathlib, sys

tools = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(tools))
import gotest

print("# What real Go says about the tests of each package: how many verdicts, and the first half of the SHA-256 of the")
print("# sorted lines. tools/ci/verdicts.py wrote this.")
logs = {}
for system, file in zip(["linux", "macos", "windows"], sys.argv[1:], strict=True):
    logs[system] = gotest.by_package(pathlib.Path(file).read_text("utf-8", "replace"))
for package in [*(tools / "gotest.txt").read_text().splitlines(), "internal/fourslash/tests"]:
    if not package or package[0] == "#":
        continue
    lines = {}
    test = lambda verdict: verdict.split(" ", 1)[1]
    tests = {test(v).split("/")[0] for v in logs["linux"][package][1]}
    for system, found in logs.items():
        never = gotest.left_out(system)
        ok, verdicts = found[package]
        if not ok:
            sys.exit(f"{package} fails with Go on {system}")
        lines[system] = gotest.summary({v for v in verdicts if test(v).split("/")[0] in tests and not never(package, test(v))})
    if len(set(lines.values())) == 1:
        lines = {"all": lines["linux"]}
    for system, line in lines.items():
        print(package, system, line)
