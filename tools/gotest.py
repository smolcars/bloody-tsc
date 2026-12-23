#!/usr/bin/env python3
"""Runs the translated tests of Go packages and compares every verdict with real Go. See tools/gotest.sh.

A process runs some tests of one package. If one of them panics or never ends, those that have no verdict
run again, each alone. What Go says is kept in SRC/../go-verdicts, because the source never changes.
CI has no Go to ask: with --verdicts it compares with the hashes in that file, which tools/ci/verdicts.py wrote.
"""
import argparse, fnmatch, hashlib, os, pathlib, re, shutil, signal, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

MODULE = "github.com/microsoft/TypeScript/tsc/"
VERDICT = re.compile(r"^ *--- (PASS|FAIL|SKIP): (\S+)", re.M)
SYSTEM = {"darwin": "macos", "win32": "windows"}.get(sys.platform, "linux")


def by_package(text):
    """What go test -v printed: for each package whether it is "ok", and its verdicts."""
    found, start = {}, 0
    # The output of a package ends with its name after "ok" or "FAIL", or "?" if it has no tests on this system.
    for m in re.finditer(rf"^(ok|FAIL|\?)\s+{re.escape(MODULE)}(\S+).*\n", text, re.M):
        found[m[2]] = m[1] != "FAIL", {f"{v} {n}" for v, n in VERDICT.findall(text[start:m.start()])}
        start = m.end()
    return found


def left_out(system=SYSTEM):
    """Reads leave-out.txt and returns a function (package, test) -> bool. A test takes its subtests with it."""
    never = {}
    for line in (pathlib.Path(__file__).parent / "go2blood/leave-out.txt").read_text().splitlines():
        if line and line[0] != "#":
            package, test = line.split()[:2]
            package, _, only = package.partition("@")
            if only in ("", system):
                never.setdefault(package, []).append(test)
    return lambda package, test: any(fnmatch.fnmatchcase(test, n) or fnmatch.fnmatchcase(test, n + "/*") for n in never.get(package, ()))


def summary(verdicts):
    """The number of verdicts and their hash, as in the file for --verdicts."""
    return f"{len(verdicts)} {hashlib.sha256(''.join(sorted(v + chr(10) for v in verdicts)).encode()).hexdigest()[:32]}"


def ask_go(src, packages, kept):
    """Runs go test for the packages that have no file in the directory `kept` yet."""
    file = lambda p: kept / (p.replace("/", "-") + ".txt")
    missing = [p for p in packages if not file(p).exists()]
    failed = {}
    if missing:
        r = subprocess.run(["go", "test", "-count=1", "-v", "-p", "4", *("./" + p for p in missing)],
                           cwd=src, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        kept.mkdir(exist_ok=True)
        for package, (ok, found) in by_package(r.stdout.decode("utf-8", "replace")).items():
            lines = "".join(sorted(v + "\n" for v in found))
            if ok:
                file(package).write_text(lines)
            else:
                failed[package] = lines
    return {p: set((failed[p] if p in failed else file(p).read_text() if file(p).exists() else "").splitlines()) for p in packages}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("dir", type=pathlib.Path)
    p.add_argument("packages", nargs="+")
    p.add_argument("--src", type=pathlib.Path)
    p.add_argument("--verdicts", type=pathlib.Path)
    p.add_argument("--jobs", type=int, default=os.cpu_count() if os.environ.get("CI") else 8, help="processes at a time")
    p.add_argument("--batch", type=int, default=20, help="tests in one process")
    p.add_argument("--seconds", type=int, default=60, help="time limit of a process")
    p.add_argument("--lines", type=int, default=8, help="how much to show of what a failed test prints")
    a = p.parse_args()
    # In the background a shell makes programs ignore this, but some tests send it to others.
    signal.signal(signal.SIGINT, signal.default_int_handler)
    began = time.time()

    never = left_out()
    out = a.dir.resolve() / "out"
    program = a.dir.resolve() / "tests.out"
    shutil.rmtree(out, ignore_errors=True)

    def run(package, tests, name):
        """Runs tests in one process and returns what they print. The file is there to look at later."""
        path = out / package.replace("/", "-") / (name + ".txt")
        start = time.time()
        with open(path, "wb") as f:
            q = subprocess.Popen([program, *tests], cwd=a.src / package, env=os.environ | {"TEST_PACKAGE": package, "TSC_ROOT": str(a.src)},
                                 stdin=subprocess.DEVNULL, stdout=f, stderr=subprocess.STDOUT, start_new_session=os.name == "posix")
            try:
                q.wait(a.seconds)
            except subprocess.TimeoutExpired:
                f.write(b"timeout\n")
            # Also ends what the tests have started.
            if os.name == "posix":
                try:
                    os.killpg(q.pid, signal.SIGKILL)
                except (ProcessLookupError, PermissionError):  # macOS says the second one of processes that have ended
                    pass
            elif q.poll() is None:
                subprocess.run(["taskkill", "/F", "/T", "/PID", str(q.pid)], capture_output=True)
            q.wait()
        slowest.append((time.time() - start, f"{package} {name}"))
        return path.read_text("utf-8", "replace")

    def printed(text, test):
        """The part of the output that belongs to a test."""
        i = text.find(f"=== RUN   {test}\n")
        end = text.find(f"\n--- FAIL: {test}\n", i)
        lines = text[max(i, 0):end if end >= 0 else None].splitlines()
        return [l[:300] for l in lines if not re.match(r"=== RUN| *--- PASS|PASS$|FAIL$", l)][:a.lines]

    ours = {p: set() for p in a.packages}
    shown = {p: [] for p in a.packages}
    slowest = []

    def take(package, tests, text):
        """Notes the verdicts and returns the tests that have none."""
        found = VERDICT.findall(text)
        ours[package].update(f"{v} {n}" for v, n in found)
        for v, n in found:
            if v == "FAIL" and "/" not in n:
                shown[package] += [f"FAIL {n}", *("    " + l for l in printed(text, n))]
        return set(tests) - {n for _, n in found}

    with ThreadPoolExecutor(1) as other, ThreadPoolExecutor(a.jobs) as pool:
        go = None if a.verdicts else other.submit(ask_go, a.src, a.packages, a.src.parent / "go-verdicts")
        parts = []
        for package in a.packages:
            (out / package.replace("/", "-")).mkdir(parents=True)
            r = subprocess.run([program, "list"], cwd=a.src / package, env=os.environ | {"TEST_PACKAGE": package}, stdout=subprocess.PIPE, text=True)
            tests = [t for t in r.stdout.split() if not never(package, t)]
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
        go = go.result() if go else None

    hashes = {}
    if a.verdicts:
        for line in a.verdicts.read_text().splitlines():
            if line and line[0] != "#":
                package, system, rest = line.split(" ", 2)
                if system in ("all", SYSTEM):
                    hashes[package] = rest
    bad = 0
    total = {"PASS": 0, "FAIL": 0, "SKIP": 0}
    for package in a.packages:
        count = lambda verdicts: ", ".join(f"{sum(l.startswith(v) for l in verdicts)} {v.lower()}" for v in total)
        for v in total:
            total[v] += sum(l.startswith(v) for l in ours[package])
        if a.verdicts:
            same = summary(ours[package]) == hashes.get(package)
            note = f"differ from Go's {hashes.get(package)}, these are {summary(ours[package])}"
        else:
            theirs = {l for l in go[package] if not never(package, l.split(" ", 1)[1])}
            same = ours[package] == theirs
            note = f"{len(ours[package] ^ theirs)} lines differ from Go's {count(theirs)}"
        if not same:
            bad += 1
            print("\n".join(shown[package][:80]))
        print(f"{package}: {count(ours[package])}: {'same' if same else note}")
    print(f"{len(a.packages)} packages, {len(a.packages) - bad} same as Go: " + ", ".join(f"{n} {v.lower()}" for v, n in total.items()) + f" in {time.time() - began:.0f} s")
    print("Slowest processes: " + ", ".join(f"{name} {took:.1f} s" for took, name in sorted(slowest, reverse=True)[:5]))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
