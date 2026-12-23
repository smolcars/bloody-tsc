#!/usr/bin/env python3
"""Runs the translated tests of Go packages and compares every verdict with real Go. See tools/gotest.sh.

A process runs some tests of one package. If one of them panics or never ends, those that have no verdict
run again, each alone. What Go says is kept in SRC/../go-verdicts, because the source never changes.
"""
import argparse, fnmatch, os, pathlib, re, shutil, signal, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

MODULE = "github.com/microsoft/TypeScript/tsc/"
VERDICT = re.compile(r"^ *--- (PASS|FAIL|SKIP): (\S+)", re.M)


def ask_go(src, packages, kept):
    """Runs go test for the packages that have no file in the directory `kept` yet."""
    file = lambda p: kept / (p.replace("/", "-") + ".txt")
    missing = [p for p in packages if not file(p).exists()]
    failed = {}
    if missing:
        r = subprocess.run(["go", "test", "-count=1", "-v", "-p", "4", *("./" + p for p in missing)],
                           cwd=src, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        kept.mkdir(exist_ok=True)
        # The output of a package ends with "ok" or "FAIL" and its name.
        start = 0
        text = r.stdout.decode("utf-8", "replace")
        for m in re.finditer(rf"^(ok|FAIL)\s+{re.escape(MODULE)}(\S+).*\n", text, re.M):
            found = VERDICT.findall(text[start:m.start()])
            start = m.end()
            lines = "".join(sorted({f"{v} {n}\n" for v, n in found}))
            if m[1] == "ok":
                file(m[2]).write_text(lines)
            else:
                failed[m[2]] = lines
    return {p: set((failed[p] if p in failed else file(p).read_text() if file(p).exists() else "").splitlines()) for p in packages}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("dir", type=pathlib.Path)
    p.add_argument("packages", nargs="+")
    p.add_argument("--src", type=pathlib.Path)
    p.add_argument("--jobs", type=int, default=8, help="processes at a time")
    p.add_argument("--batch", type=int, default=20, help="tests in one process")
    p.add_argument("--seconds", type=int, default=60, help="time limit of a process")
    p.add_argument("--lines", type=int, default=8, help="how much to show of what a failed test prints")
    a = p.parse_args()
    # In the background a shell makes programs ignore this, but some tests send it to others.
    signal.signal(signal.SIGINT, signal.default_int_handler)
    began = time.time()

    never = {}
    for line in (pathlib.Path(__file__).parent / "go2blood/leave-out.txt").read_text().splitlines():
        if line and line[0] != "#":
            package, test = line.split()[:2]
            never.setdefault(package, []).append(test)
    # A test that is left out takes its subtests with it.
    left_out = lambda package, test: any(fnmatch.fnmatchcase(test, n) or fnmatch.fnmatchcase(test, n + "/*") for n in never.get(package, ()))
    out = a.dir / "out"
    shutil.rmtree(out, ignore_errors=True)

    def run(package, tests, name):
        """Runs tests in one process and returns what they print. The file is there to look at later."""
        path = out / package.replace("/", "-") / (name + ".txt")
        with open(path, "wb") as f:
            q = subprocess.Popen([a.dir / "tests.out", *tests], cwd=a.src / package, env=os.environ | {"TEST_PACKAGE": package, "TSC_ROOT": str(a.src)},
                                 stdin=subprocess.DEVNULL, stdout=f, stderr=subprocess.STDOUT, start_new_session=True)
            try:
                q.wait(a.seconds)
            except subprocess.TimeoutExpired:
                f.write(b"timeout\n")
            # Also ends what the tests have started.
            try:
                os.killpg(q.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            q.wait()
        return path.read_text("utf-8", "replace")

    def printed(text, test):
        """The part of the output that belongs to a test."""
        i = text.find(f"=== RUN   {test}\n")
        end = text.find(f"\n--- FAIL: {test}\n", i)
        lines = text[max(i, 0):end if end >= 0 else None].splitlines()
        return [l[:300] for l in lines if not re.match(r"=== RUN| *--- PASS|PASS$|FAIL$", l)][:a.lines]

    ours = {p: set() for p in a.packages}
    shown = {p: [] for p in a.packages}

    def take(package, tests, text):
        """Notes the verdicts and returns the tests that have none."""
        found = VERDICT.findall(text)
        ours[package].update(f"{v} {n}" for v, n in found)
        for v, n in found:
            if v == "FAIL" and "/" not in n:
                shown[package] += [f"FAIL {n}", *("    " + l for l in printed(text, n))]
        return set(tests) - {n for _, n in found}

    with ThreadPoolExecutor(1) as other, ThreadPoolExecutor(a.jobs) as pool:
        go = other.submit(ask_go, a.src, a.packages, a.src.parent / "go-verdicts")
        parts = []
        for package in a.packages:
            (out / package.replace("/", "-")).mkdir(parents=True)
            r = subprocess.run([a.dir / "tests.out", "list"], cwd=a.src / package, env=os.environ | {"TEST_PACKAGE": package}, stdout=subprocess.PIPE, text=True)
            tests = [t for t in r.stdout.split() if not left_out(package, t)]
            for i in range(0, len(tests), a.batch):
                part = tests[i:i + a.batch]
                parts.append((package, part, pool.submit(run, package, part, "from-" + part[0])))
        alone = []
        for package, part, job in parts:
            for test in sorted(take(package, part, job.result())):
                alone.append((package, test, pool.submit(run, package, [test], test)))
        for package, test, job in alone:
            text = job.result()
            if take(package, [test], text):
                ours[package].add(f"FAIL {test}")
                shown[package] += [f"FAIL {test}", *("    " + l for l in printed(text, test)), "    " + text.rstrip()[-300:].split("\n")[-1]]
        go = go.result()

    bad = 0
    total = {"PASS": 0, "FAIL": 0, "SKIP": 0}
    for package in a.packages:
        theirs = {l for l in go[package] if not left_out(package, l.split(" ", 1)[1])}
        differ = ours[package] ^ theirs
        count = lambda verdicts: ", ".join(f"{sum(l.startswith(v) for l in verdicts)} {v.lower()}" for v in total)
        for v in total:
            total[v] += sum(l.startswith(v) for l in ours[package])
        if differ or not theirs and ours[package]:
            bad += 1
            print("\n".join(shown[package][:80]))
        note = f"{len(differ)} lines differ from Go's {count(theirs)}" if differ else "same"
        print(f"{package}: {count(ours[package])}: {note}" + (f". Left out: {', '.join(never[package])}" if package in never else ""))
    print(f"{len(a.packages)} packages, {len(a.packages) - bad} same as Go: " + ", ".join(f"{n} {v.lower()}" for v, n in total.items()) + f" in {time.time() - began:.0f} s")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
