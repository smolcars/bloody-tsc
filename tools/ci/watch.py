#!/usr/bin/env python3
"""Changes files under tsc --watch and tsc --build --watch, and checks what each says after every change.
  tools/ci/watch.py TSC [--restarts]
With --restarts both run a second time with a memory limit of 0. Then our tsc starts itself again in place of
every rebuild, and must say the same. Go's tsc has no such limit.
Only the last build after a change counts: how many there are depends on the system."""
import os, re, shutil, subprocess, sys, tempfile, threading, time

LIB = "lib/a.ts"
APP = "src/b.ts"
GOOD_LIB = "export const a: number = 1;\n"
GOOD_APP = 'import { a } from "../lib/a";\nexport const b: number = a;\n'
WRONG_TYPE = "src/b.ts(2,14): error TS2322: Type 'string' is not assignable to type 'number'."


class Watch:
    def __init__(self, tsc, build, restarts):
        self.dir = os.path.realpath(tempfile.mkdtemp(prefix="tsc-watch-"))
        self.failed = False
        self.passed = False
        self.name = ("--build --watch" if build else "--watch") + (", restarts" if restarts else "")
        self.restarts = restarts
        if build:
            options = '{"compilerOptions": {"composite": true, "rootDir": ".", "outDir": "../out/%s"}%s}'
            self.put("lib/tsconfig.json", options % ("lib", ""))
            self.put("src/tsconfig.json", options % ("src", ', "references": [{"path": "../lib"}]'))
        else:
            self.put("tsconfig.json", '{"compilerOptions": {"rootDir": ".", "outDir": "out"}, "include": ["lib", "src"]}')
        self.config = "src/tsconfig.json" if build else "tsconfig.json"
        self.put(LIB, GOOD_LIB)
        self.put(APP, GOOD_APP)
        if hasattr(os, "mkfifo"):
            # Whoever opens it waits, unless they take care.
            os.mkfifo(self.path("pipe"))
        self.text = b""
        self.errors = tempfile.TemporaryFile()
        args = ["--build", "src"] if build else ["--project", "."]
        env = {**os.environ, "BLOODY_TSC_WATCH_LIMIT": "0"} if restarts else None
        self.process = subprocess.Popen(
            [tsc, *args, "--watch", "--pretty", "false"],
            cwd=self.dir, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=self.errors, env=env,
        )
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        while part := os.read(self.process.stdout.fileno(), 1 << 16):
            self.text += part

    # As an editor does it: nobody sees half a file.
    def put(self, path, text):
        path = os.path.join(self.dir, path)
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path + "~", "w", newline="") as f:
            f.write(text)
        for _ in range(100):
            try:
                return os.replace(path + "~", path)
            except PermissionError:  # Windows, while tsc reads the file
                time.sleep(0.02)
        raise SystemExit(f"cannot write {path}")

    # What tsc wrote to standard error: a line for each time that it started again.
    def error_text(self):
        size = os.fstat(self.errors.fileno()).st_size
        self.errors.seek(0)
        return self.errors.read(size).decode()

    def path(self, path):
        return os.path.join(self.dir, path)

    # What the last build after a place in the text said, or None if none has started there or it is not done.
    def messages(self, since):
        text = self.text[since:].decode().replace("\r", "")
        _, *builds = re.split(r"Starting (?:incremental )?compilation.*\n", text)
        if not builds or "Watching for file changes" not in builds[-1]:
            return None
        return [line for line in builds[-1].split("\n") if line and "Watching for file changes" not in line]

    # Does the change, and waits until the last build has these messages, and this file is there.
    def step(self, name, change, errors=[], file=None):
        if self.failed:
            return
        start = time.time()
        before = 0
        restarts = self.error_text().count("tsc starts again")
        if change:
            before = len(self.text)
            change()
        while True:
            took = time.time() - start
            if self.messages(before) == errors and (file is None or os.path.exists(self.path(file))):
                print(f"{self.name}: {name}: ok, {took * 1000:.0f} ms", flush=True)
                break
            if took > 15 or self.process.poll() is not None:
                self.failed = True
                print(f"{self.name}: {name}: WRONG, wanted {errors}, exit status {self.process.poll()}\n{self.text[before:].decode()}", flush=True)
                break
            time.sleep(0.01)
        # Nothing more may come that changes the result. A build that started in the meantime has to end first.
        time.sleep(0.3)
        while not self.failed and self.messages(before) is None and time.time() - start < 15 and self.process.poll() is None:
            time.sleep(0.01)
        if not self.failed and self.messages(before) != errors:
            self.failed = True
            print(f"{self.name}: {name}: WRONG later\n{self.text[before:].decode()}", flush=True)
        text = self.text[before:].decode()
        starts = text.count("Starting compilation in watch mode"), "Starting incremental compilation" in text
        # Other changes in the directory for temporary files can lead to more builds.
        if starts != (0, True) and (change or starts[0] != 1):
            self.failed = True
            print(f"{self.name}: {name}: WRONG start of the build\n{text}", flush=True)
        restarted = self.error_text().count("tsc starts again") > restarts
        if change and restarted != self.restarts:
            self.failed = True
            print(f"{self.name}: {name}: WRONG, {'a' if restarted else 'no'} restart\n{self.error_text()}", flush=True)

    def run(self):
        self.step("start", None, file="out/src/b.js")
        self.step("error in another file", lambda: self.put(LIB, 'export const a: string = "x";\n'), [WRONG_TYPE])
        self.step("repaired", lambda: self.put(LIB, GOOD_LIB))
        self.step("new file", lambda: self.put("src/new.ts", "export const n: string = 5;\n"),
                  ["src/new.ts(1,14): error TS2322: Type 'number' is not assignable to type 'string'."])
        self.step("file removed", lambda: os.remove(self.path("src/new.ts")))
        self.step("new directories", lambda: self.put("src/deep/er/c.ts", "export const c = 1;\n"), file="out/src/deep/er/c.js")
        self.step("missing module", lambda: self.put(APP, 'import { c } from "./deep/er/c";\nimport { q } from "./later";\nexport const b = c + q;\n'),
                  ["src/b.ts(2,19): error TS2307: Cannot find module './later' or its corresponding type declarations."])
        self.step("module appears", lambda: self.put("src/later.ts", "export const q = 1;\n"), file="out/src/later.js")
        self.step("module renamed", lambda: os.rename(self.path("src/later.ts"), self.path("src/gone.ts")),
                  ["src/b.ts(2,19): error TS2307: Cannot find module './later' or its corresponding type declarations."])
        self.step("and back", lambda: os.rename(self.path("src/gone.ts"), self.path("src/later.ts")))
        self.step("no more imports", lambda: self.put(APP, "const z = 1;\nexport const b = 1;\n"))
        self.step("directory removed", lambda: shutil.rmtree(self.path("src/deep")))
        with open(self.path(self.config)) as f:
            config = f.read()
        self.step("other options", lambda: self.put(self.config, config.replace('"rootDir"', '"noUnusedLocals": true, "rootDir"')),
                  ["src/b.ts(1,7): error TS6133: 'z' is declared but its value is never read."])
        unexpected = [line for line in self.error_text().splitlines() if "tsc starts again" not in line]
        if unexpected:
            print(f"{self.name}: WRONG, on standard error:\n" + "\n".join(unexpected), flush=True)
        self.passed = not self.failed and not unexpected

    def close(self):
        self.process.kill()
        self.process.wait()
        shutil.rmtree(self.dir, ignore_errors=True)


def main():
    kinds = [False, True] if "--restarts" in sys.argv else [False]
    watches = [Watch(os.path.abspath(sys.argv[1]), build, restarts) for restarts in kinds for build in (False, True)]
    threads = [threading.Thread(target=w.run) for w in watches]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    for w in watches:
        w.close()
    sys.exit(not all(w.passed for w in watches))


main()
