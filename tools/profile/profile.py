#!/usr/bin/env python3
"""Where a Blood program spends its processor time, on Linux, without perf.

    tools/profile/profile.py [--top 60] [--callers NAME] PROGRAM ARGS...

Build the program with --symbols. Prints the functions with the most samples: "self" is the share of samples in
the function itself. --callers NAME prints who called the functions that have NAME in their name. Callers are a
guess from what lies on the stack, good enough for a share.
"""
import argparse, array, bisect, collections, os, pathlib, resource, subprocess, sys, tempfile

p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
p.add_argument("--top", type=int, default=60)
p.add_argument("--callers")
p.add_argument("program")
p.add_argument("args", nargs=argparse.REMAINDER)
a = p.parse_args()
here = pathlib.Path(__file__).parent
with tempfile.TemporaryDirectory() as tmp:
    lib = f"{tmp}/sampler.so"
    subprocess.run(["cc", "-O2", "-shared", "-fPIC", "-o", lib, here / "sampler.c"], check=True)
    env = os.environ | {"LD_PRELOAD": lib, "SAMPLES": f"{tmp}/samples"}
    subprocess.run([os.path.realpath(a.program), *a.args], env=env, stdout=subprocess.DEVNULL)
    used = resource.getrusage(resource.RUSAGE_CHILDREN)
    with open(f"{tmp}/samples", "rb") as f:
        head = array.array("Q", f.read(128))
        n = min(head[0], 1 << 20)
        data = array.array("Q", f.read(128 * n))
base = head[1]
names, starts = [], []
for line in subprocess.run(["nm", "-n", "--defined-only", a.program], capture_output=True, text=True).stdout.splitlines():
    at, kind, name = line.split(" ", 2)
    if kind in "tTwW":
        starts.append(int(at, 16))
        names.append(name)


def name(at):
    i = bisect.bisect_right(starts, at - base) - 1
    return names[i] if 0 <= i and at >= base and at < head[2] else "(system)"


self_time, called = collections.Counter(), collections.Counter()
for i in range(0, len(data), 16):
    f = name(data[i])
    if a.callers and a.callers not in f:
        continue
    self_time[f] += 1
    if a.callers:
        chain = [x for x in (name(v - 1) for v in data[i + 1 : i + 16] if v) if a.callers not in x]
        called[chain[0] if chain else "?"] += 1
print(f"{n} samples, {used.ru_utime:.2f} s user, {used.ru_stime:.2f} s system")
for f, c in (called if a.callers else self_time).most_common(a.top):
    print(f"{100 * c / max(n, 1):6.2f}%  {f}")
