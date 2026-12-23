#!/usr/bin/env python3
"""Where a Blood program spends its processor time, on Linux, without perf.

    tools/profile/profile.py [--top 60] [--save FILE] PROGRAM ARGS...
    tools/profile/profile.py [--top 60] [--under NAME | --callers NAME | --code NAME] --load FILE

Build the program with --symbols. For each function: "self" is the share of samples in the function itself,
"all" with what it calls. --under NAME counts only samples inside of functions that have NAME in their name,
and shows how the time below them divides. --callers NAME shows who called them. --code NAME shows the
instructions of a function with their samples: the one after a slow read waits for it. --save keeps the samples for
more questions.
"""
import argparse, array, bisect, collections, os, pathlib, pickle, re, resource, subprocess, tempfile

p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
p.add_argument("--top", type=int, default=60)
p.add_argument("--under")
p.add_argument("--callers")
p.add_argument("--code")
p.add_argument("--save", type=pathlib.Path)
p.add_argument("--load", type=pathlib.Path)
p.add_argument("program", nargs="?")
p.add_argument("args", nargs=argparse.REMAINDER)
a = p.parse_args()
here = pathlib.Path(__file__).parent


def record():
    with tempfile.TemporaryDirectory(dir=os.environ.get("BLOODY_TSC_CACHE") or pathlib.Path.home() / ".cache/bloody-tsc") as tmp:
        lib = f"{tmp}/sampler.so"
        subprocess.run(["cc", "-O2", "-shared", "-fPIC", "-o", lib, here / "sampler.c"], check=True)
        env = os.environ | {"LD_PRELOAD": lib, "SAMPLES": f"{tmp}/samples"}
        subprocess.run([os.path.realpath(a.program), *a.args], env=env, stdout=subprocess.DEVNULL)
        used = resource.getrusage(resource.RUSAGE_CHILDREN)
        data = array.array("Q")
        with open(f"{tmp}/samples", "rb") as f:
            data.frombytes(f.read(8))
            data.frombytes(f.read(8 * (min(data[0], 1 << 26) - 1)))
    base, end = data[1], data[2]
    names, starts = ["(system)"], [0]
    for line in subprocess.run(["nm", "-n", "--defined-only", a.program], capture_output=True, text=True).stdout.splitlines():
        at, kind, name = line.split(" ", 2)
        if kind in "tTwW":
            starts.append(int(at, 16))
            # blood$tsc_core.Map.get_<hash>$<hash>: without the hashes
            names.append(re.sub(r"(_[0-9a-f]{12,})?(\$[0-9a-f]{12,})?(\.\w+)?$", "", name.removeprefix("blood$")))
    known, stacks, leaves, i = {}, collections.Counter(), collections.Counter(), 3
    while i < len(data) and data[i]:
        leaves[data[i + 1] - base] += 1
        stack = []
        for k in range(i + 1, min(i + 1 + data[i], len(data))):
            at = data[k] - (k > i + 1)
            if at not in known:
                known[at] = names[bisect.bisect_right(starts, at - base) - 1] if base <= at < end else "(system)"
            stack.append(known[at])
        stacks[tuple(stack)] += 1
        i += 1 + data[i]
    program = os.path.realpath(a.program)
    return stacks, leaves, program, f"{used.ru_utime:.2f} s user, {used.ru_stime:.2f} s system"


stacks, leaves, program, used = pickle.loads(a.load.read_bytes()) if a.load else record()
if a.save:
    a.save.write_bytes(pickle.dumps((stacks, leaves, program, used)))
total = sum(stacks.values())
if a.code:
    table = subprocess.run(["nm", "-n", "--defined-only", program], capture_output=True, text=True).stdout.splitlines()
    for line, after in zip(table, table[1:]):
        if a.code in line:
            start, stop = int(line.split()[0], 16), int(after.split()[0], 16)
            print(line, f"{100 * sum(c for x, c in leaves.items() if start <= x < stop) / total:.2f}%")
            code = subprocess.run(["objdump", "-d", "--no-show-raw-insn", f"--start-address={start}", f"--stop-address={stop}", program], capture_output=True, text=True).stdout
            for row in code.splitlines():
                m = re.match(r"\s*([0-9a-f]+):\t(.*)", row)
                if m:
                    c = leaves[int(m[1], 16)]
                    print(f"{c if c else '':>6}  {m[1]}  {re.sub(r'<blood.*', '', m[2])}")
    raise SystemExit
own, all_, called = collections.Counter(), collections.Counter(), collections.Counter()
for stack, count in stacks.items():
    if a.under:
        # Down from the outermost of these functions.
        last = max((i for i, f in enumerate(stack) if a.under in f), default=-1)
        if last < 0:
            continue
        stack = stack[: last + 1]
    if a.callers:
        first = next((i for i, f in enumerate(stack) if a.callers in f), -1)
        if first >= 0:
            called[next((f for f in stack[first:] if a.callers not in f), "?")] += count
        continue
    own[stack[0]] += count
    for f in set(stack):
        all_[f] += count
print(f"{total} samples, {used}")
if a.callers:
    for f, c in called.most_common(a.top):
        print(f"{100 * c / total:6.2f}%  {f}")
else:
    print("   self      all")
    for f, c in own.most_common(a.top):
        print(f"{100 * c / total:6.2f}%  {100 * all_[f] / total:6.2f}%  {f}")
    print("\n    all     self")
    for f, c in all_.most_common(a.top):
        print(f"{100 * c / total:6.2f}%  {100 * own[f] / total:6.2f}%  {f}")
