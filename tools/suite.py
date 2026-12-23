#!/usr/bin/env python3
"""Runs TypeScript's own compiler tests, translated to Blood, in many processes.

    tools/suite.py PROGRAM [--shards 100] [--jobs N] [--list FILE] [--package internal/testrunner]

PROGRAM is the translated test program of a Go package: tools/suite.sh builds it. Each process runs every
n-th test and ends. Nothing is freed, so one process for all tests would need far too much memory. But each
one reads all 13,000 test files first, which takes 0.3 s, so there should not be many more than needed.
A slice that the system kills runs again at the end, alone.

Fails if a test fails, if a slice ends early, or if the list of verdicts isn't the one real Go gives
(tools/suite.txt has its hash). --list writes the verdicts, sorted, to compare them with Go's.
"""
import argparse, hashlib, os, pathlib, queue, re, subprocess, sys, threading, time

VERDICT = re.compile(r"^ *--- (PASS|FAIL|SKIP): (.*?)(?: \([0-9.]+s\))?$")


def link(at: pathlib.Path, to: pathlib.Path):
    """A link to a directory. Windows allows plain users only junctions."""
    if at.exists():
        return
    if os.name == "nt":
        import _winapi
        _winapi.CreateJunction(str(to), str(at))
    else:
        at.symlink_to(to)


def make_root(at: pathlib.Path, src: pathlib.Path) -> pathlib.Path:
    """A source tree in which only testdata/baselines/local is its own: each process deletes and fills it."""
    (at / "testdata/baselines/local").mkdir(parents=True, exist_ok=True)
    (at / "go.mod").write_bytes((src / "go.mod").read_bytes())
    for name in ["internal", "cmd", "testdata/tests", "testdata/fixtures", "testdata/baselines/reference"]:
        if (src / name).exists():
            link(at / name, src / name)
    return at


def main() -> int:
    cache = pathlib.Path(os.environ.get("BLOODY_TSC_CACHE") or pathlib.Path.home() / ".cache/bloody-tsc")
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("program", type=pathlib.Path)
    p.add_argument("--shards", type=int, default=100)
    cpus = os.cpu_count() or 2
    p.add_argument("--jobs", type=int, default=cpus if os.environ.get("CI") else max(1, cpus // 2))
    p.add_argument("--package", default="internal/testrunner")
    p.add_argument("--src", type=pathlib.Path, default=cache / "upstream-7.1.2/tsc")
    p.add_argument("--work", type=pathlib.Path, default=cache / "suite-roots")
    p.add_argument("--list", type=pathlib.Path)
    p.add_argument("--timeout", type=int, default=300, help="seconds for one slice")
    a = p.parse_args()
    program, src = a.program.resolve(), a.src.resolve()
    work, verdicts, bad, again, lock = queue.Queue(), {}, [], [], threading.Lock()
    slices = []

    def run(i: int, root: pathlib.Path, last: bool):
        began = time.time()
        env = os.environ | {"TSC_ROOT": str(root), "TEST_SHARD": f"{i}/{a.shards}"}
        try:
            r = subprocess.run([program], cwd=src / a.package, env=env, capture_output=True, timeout=a.timeout)
            code, out = r.returncode, r.stdout + r.stderr
        except subprocess.TimeoutExpired as e:
            code, out = "timeout", (e.stdout or b"") + (e.stderr or b"")
        lines = out.decode("utf-8", "replace").splitlines()
        found = {m[2]: m[1] for m in map(VERDICT.match, lines) if m}
        with lock:
            slices.append((time.time() - began, i))
            # 1: a test failed, and its verdict says so. Anything else: the process ended too early.
            if code not in (0, 1) or not found:
                if last:
                    bad.append(f"slice {i} ended early ({code}): " + " | ".join(lines[-3:])[:600])
                else:
                    again.append(i)
                    return
            for name, verdict in found.items():
                # The tests that hold the others are in every slice.
                if verdict == "FAIL" or name not in verdicts:
                    verdicts[name] = verdict
            if code == 1 and "FAIL" not in found.values():
                bad.append(f"slice {i} says that it failed, but no test did: " + " | ".join(lines[-3:])[:600])
            if "FAIL" in found.values():
                bad.append(f"slice {i}:\n" + "\n".join(l[:300] for l in lines if not re.match(r" *(--- (PASS|SKIP)|=== )", l))[:3000])

    def worker(n: int):
        root = make_root(a.work / str(n), src)
        while True:
            try:
                i = work.get_nowait()
            except queue.Empty:
                return
            run(i, root, last=False)

    began = time.time()
    for i in range(a.shards):
        work.put(i)
    threads = [threading.Thread(target=worker, args=(n,)) for n in range(a.jobs)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    if again:
        print(f"{len(again)} slices ended early, again one at a time: {sorted(again)}")
        for i in sorted(again):
            run(i, a.work / "0", last=True)

    lines = sorted(f"{v} {n}" for n, v in verdicts.items())
    text = "\n".join(lines) + "\n"
    if a.list:
        a.list.write_text(text, encoding="utf-8", newline="\n")
    for b in bad[:20]:
        print(b)
    count = lambda v: sum(x == v for x in verdicts.values())
    slow = ", ".join(f"{i} {s:.1f} s" for s, i in sorted(slices, reverse=True)[:3])
    print(f"{count('PASS')} pass, {count('FAIL')} fail, {count('SKIP')} skip in {time.time() - began:.0f} s. Slowest slices: {slow}")
    expected = pathlib.Path(__file__).with_name("suite.txt").read_text().split("\n")
    expected = dict(l.split(" ", 1) for l in expected if l and l[0] != "#")
    digest = hashlib.sha256(text.encode()).hexdigest()
    if a.package in expected and expected[a.package] != digest:
        print(f"The verdicts differ from Go's: their hash is {digest}")
        return 1
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
