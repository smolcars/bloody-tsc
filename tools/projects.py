#!/usr/bin/env python3
"""Checks popular TypeScript projects with a tsc and compares it with the reference tsc 7.1.2.

    tools/projects.py TSC [NAME...] [--emit] [--runs N] [--ref TSC] [--list]

For each configuration: the messages and the exit code must be the same. --emit also writes all JavaScript,
declarations and source maps, and compares them file by file. Prints the median time, processor time and the
peak memory of both. tools/projects-setup.sh fetches the projects. Differences stay in ~/.cache/bloody-tsc/projects/out.
"""
import argparse, difflib, hashlib, os, pathlib, re, shutil, statistics, subprocess, sys, time

# name, project, configuration, more options for a check. The first ones are the benchmarks of ts-rust.
CONFIGS = """
vscode vscode src/tsconfig.json
sentry sentry tsconfig.json
playwright playwright tsconfig.json
typeorm typeorm packages/typeorm/tsconfig.bench.json
excalidraw excalidraw tsconfig.bench.json
trpc-server trpc packages/server/tsconfig.json
trpc-client trpc packages/client/tsconfig.json
t3-server t3code apps/server/tsconfig.json
t3-web t3code apps/web/tsconfig.json
t3-mobile t3code apps/mobile/tsconfig.json
t3-client-runtime t3code packages/client-runtime/tsconfig.json
t3-shared t3code packages/shared/tsconfig.json
query-core query packages/query-core/tsconfig.json
react-query query packages/react-query/tsconfig.json
vue-query query packages/vue-query/tsconfig.json
effect effect packages/effect/tsconfig.json --declarationMap false
effect-tests effect tsconfig.tests.json --declarationMap false
"""
CHECK = ["--noEmit", "--incremental", "false", "--composite", "false", "--pretty", "false"]
EMIT = ["--noEmit", "false", "--emitDeclarationOnly", "false", "--noEmitOnError", "false", "--declaration",
        "--sourceMap", "--declarationMap", "--incremental", "false", "--composite", "false", "--pretty", "false"]


def run(tsc, args, cwd, out):
    """Exit code, seconds, processor seconds and peak memory in MB. The messages go into the file out."""
    with open(out, "wb") as f:
        began = time.perf_counter()
        p = subprocess.Popen([tsc, *args], cwd=cwd, stdout=f, stderr=subprocess.STDOUT)
        _, status, usage = os.wait4(p.pid, 0)
        seconds = time.perf_counter() - began
        p.returncode = os.waitstatus_to_exitcode(status)
    return p.returncode, seconds, usage.ru_utime + usage.ru_stime, usage.ru_maxrss / (1 << 20 if sys.platform == "darwin" else 1024)


def tree(root: pathlib.Path):
    return {str(f.relative_to(root)): hashlib.sha256(f.read_bytes()).hexdigest() for f in root.rglob("*") if f.is_file()}


def main() -> int:
    cache = pathlib.Path(os.environ.get("BLOODY_TSC_CACHE") or pathlib.Path.home() / ".cache/bloody-tsc")
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("tsc", type=pathlib.Path)
    p.add_argument("names", nargs="*")
    p.add_argument("--emit", action="store_true")
    p.add_argument("--runs", type=int, default=1)
    p.add_argument("--ref", type=pathlib.Path, default=cache / "oracle-7.1.2/tsc")
    p.add_argument("--list", action="store_true", help="only print the names")
    a = p.parse_args()
    projects, bad = cache / "projects", 0
    out = projects / "out"
    out.mkdir(exist_ok=True)
    tools = {"go": a.ref.resolve(), "blood": a.tsc.resolve()}
    configs = [l.split() for l in CONFIGS.split("\n") if l]
    if unknown := set(a.names) - {n for c in configs for n in c[:2]}:
        p.error(f"no configuration {', '.join(sorted(unknown))}")
    print(f"{'':18}{'messages':>9}{'files':>7}{'go s':>8}{'blood s':>9}{'faster':>8}{'go cpu':>8}{'blood cpu':>10}{'go MB':>8}{'blood MB':>10}")
    ratios = []
    for name, project, config, *more in configs:
        if a.names and name not in a.names and project not in a.names:
            continue
        if a.list:
            print(name)
            continue
        if not (projects / project / ".ready").exists():
            print(f"{name:18} not fetched")
            continue
        code, files = {}, {}
        seconds, cpu, memory = ({k: [] for k in tools} for _ in range(3))
        for _ in range(a.runs):
            for tool, tsc in tools.items():
                args = ["-p", config, *CHECK, *more]
                if a.emit:
                    # Deep enough that a file outside of the root still lands in it. Both write into the same
                    # directory, because declarations have paths to other files.
                    to = out / "emit" / name
                    shutil.rmtree(to, ignore_errors=True)
                    deep = str(to / "a/b/c/d/e/f")
                    args = ["-p", config, *EMIT, "--outDir", deep, "--declarationDir", deep]
                code[tool], s, c, m = run(tsc, args, projects / project, out / f"{name}.{tool}.txt")
                seconds[tool].append(s)
                cpu[tool].append(c)
                memory[tool].append(m)
                if a.emit:
                    files[tool] = tree(to)
                    kept = out / "emit" / f"{name}.{tool}"
                    shutil.rmtree(kept, ignore_errors=True)
                    if to.exists():
                        to.rename(kept)
        # After a panic (tsc itself has some) only the message counts, not the stack.
        text = {t: re.split(r"^goroutine \d+ \[", (out / f"{name}.{t}.txt").read_text("utf-8", "replace"), maxsplit=1,
                            flags=re.M)[0].splitlines() for t in tools}
        notes = []
        if code["go"] != code["blood"]:
            notes.append(f"exit code {code['blood']}, not {code['go']}")
        if text["go"] != text["blood"]:
            diff = [l for l in difflib.unified_diff(text["go"], text["blood"], "go", "blood", lineterm="", n=0)]
            notes.append(f"{sum(l[0] in '+-' for l in diff[2:])} lines differ:\n    " + "\n    ".join(l[:200] for l in diff[2:8]))
        if a.emit and files["go"] != files["blood"]:
            g, b = files["go"], files["blood"]
            other = sorted(f for f in g.keys() | b.keys() if g.get(f) != b.get(f))
            notes.append(f"{len(other)} files differ: " + ", ".join(other[:4]))
        g, b = (statistics.median(seconds[t]) for t in ("go", "blood"))
        print(f"{name:18}{len(text['go']):9}{len(files.get('go', ())) or '-':>7}{g:8.2f}{b:9.2f}{g / b:7.2f}x"
              f"{statistics.median(cpu['go']):8.2f}{statistics.median(cpu['blood']):10.2f}"
              f"{max(memory['go']):8.0f}{max(memory['blood']):10.0f}  {'DIFFERENT' if notes else 'same'}", flush=True)
        ratios.append(g / b)
        for n in notes:
            print("  " + n, flush=True)
        bad += bool(notes)
    if ratios:
        print(f"{statistics.geometric_mean(ratios):.2f} times as fast (geometric mean)")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
