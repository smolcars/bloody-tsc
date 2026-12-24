#!/usr/bin/env python3
"""Measures the language servers of several tsc's on real projects, as an editor uses them.

    tools/editor.py TSC... [--on NAME,NAME] [--runs N] [--keys N]

Each run starts a server, opens a file, finds all references to a name, and then types at the end of the file. The
programs take turns. Prints the median time in milliseconds and the most memory in MB, that of all processes together
(from /proc, so only Linux). The first program is the reference: a second one with the same version must give the same
answers. tools/projects-setup.sh fetches the projects.
"""
import argparse, hashlib, json, os, pathlib, statistics, subprocess, sys, time

# name: project, file, a name in it that the whole project uses
FILES = {
    "vscode": ("vscode", "src/vs/editor/common/model/textModel.ts", "TextModel"),
    "excalidraw": ("excalidraw", "packages/excalidraw/components/App.tsx", "getCommonBounds"),
    "playwright": ("playwright", "packages/playwright-core/src/server/page.ts", "Page"),
    "typeorm": ("typeorm", "packages/typeorm/src/query-builder/SelectQueryBuilder.ts", "SelectQueryBuilder"),
    "query-core": ("query", "packages/query-core/src/query.ts", "QueryState"),
}
STEPS = ["open", "references", "errors", "completion", "MB"]


class Server:
    def __init__(self, program, folder):
        self.process = subprocess.Popen([program, "--lsp", "--stdio"], cwd=folder, stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.number, self.memory = 0, 0

    def send(self, message):
        body = json.dumps({"jsonrpc": "2.0", **message}).encode()
        self.process.stdin.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
        self.process.stdin.flush()

    def tell(self, method, params):
        self.send({"method": method, "params": params})

    def ask(self, method, params=None):
        """The answer, and the time at which all of it was there."""
        self.number += 1
        self.send({"id": self.number, "method": method, **({"params": params} if params else {})})
        out = self.process.stdout
        while header := out.readline():
            length = int(header.split(b":")[1])
            out.readline()
            body = out.read(length)
            now = time.perf_counter()
            message = json.loads(body)
            if "method" in message:
                if "id" in message:
                    settings = message["method"] == "workspace/configuration"
                    self.send({"id": message["id"], "result": [None] * len(message["params"]["items"]) if settings else None})
            elif message["id"] == self.number:
                if "error" in message:
                    sys.exit(f"{method}: {message['error']}")
                self.memory = max(self.memory, resident(self.process.pid))
                return message["result"], now
        sys.exit(f"{method}: the server ended")


def resident(pid):
    """MB in memory, with the processes that this one has started. What several of them share counts once."""
    try:
        size = int(pathlib.Path(f"/proc/{pid}/smaps_rollup").read_text().split("Pss:")[1].split()[0]) / 1024
        children = [c for t in pathlib.Path(f"/proc/{pid}/task").iterdir() for c in (t / "children").read_text().split()]
    except (FileNotFoundError, ProcessLookupError, IndexError):
        return 0  # It has just ended.
    return size + sum(map(resident, children))


def session(program, folder, file, name, keys):
    """One run: the time of each step, and the answers."""
    path, times, answers = folder / file, {s: [] for s in STEPS}, []
    text = path.read_text()
    before = text[:text.index(name)]
    place = {"line": before.count("\n"), "character": len(before) - before.rfind("\n") - 1}
    document = {"uri": path.as_uri()}

    began = time.perf_counter()
    server = Server(program, folder)

    def step(kind, method, params, since):
        result, now = server.ask(method, {"textDocument": document, **params})
        times[kind].append((now - since) * 1000)
        if kind == "completion":
            # Go's tsc has the names that it would import in another order each time, and some from another file.
            for item in result["items"]:
                if "autoImport" in (item.get("data") or {}):
                    del item["data"]
                    item.pop("labelDetails", None)
            result["items"].sort(key=json.dumps)
        answers.append((kind, result))

    server.ask("initialize", {
        "processId": os.getpid(), "rootUri": folder.as_uri(),
        "workspaceFolders": [{"uri": folder.as_uri(), "name": name}],
        "capabilities": {
            "textDocument": {"diagnostic": {}, "completion": {"completionItem": {"snippetSupport": True}}},
            "workspace": {"configuration": True, "didChangeWatchedFiles": {"dynamicRegistration": True}},
        },
    })
    server.tell("initialized", {})
    kind = "typescriptreact" if path.suffix == ".tsx" else "typescript"
    server.tell("textDocument/didOpen", {"textDocument": {**document, "languageId": kind, "version": 1, "text": text}})
    step("open", "textDocument/diagnostic", {}, began)
    step("references", "textDocument/references", {"position": place, "context": {"includeDeclaration": True}}, time.perf_counter())

    line, old = text.count("\n"), len(text) - text.rfind("\n") - 1
    start = {"line": line, "character": 0}
    for key in range(2 * keys):
        # An error that is another one each time, or the beginning of a name
        new = f"const typed{key}: number = 'text';" if key % 2 == 0 else "Ob"[:1 + key // 2 % 2]
        change = {"range": {"start": start, "end": {"line": line, "character": old}}, "text": new}
        if key == 0:
            change["range"]["start"] = change["range"]["end"]
            change["text"] = "\n" + new
        since = time.perf_counter()
        server.tell("textDocument/didChange", {"textDocument": {**document, "version": key + 2}, "contentChanges": [change]})
        if key == 0:
            line, start = line + 1, {"line": line + 1, "character": 0}
        old = len(new)
        if key % 2 == 0:
            step("errors", "textDocument/diagnostic", {}, since)
        else:
            step("completion", "textDocument/completion",
                 {"position": {"line": line, "character": old}, "context": {"triggerKind": 1}}, since)
    times["MB"].append(server.memory)
    server.ask("shutdown")
    server.send({"method": "exit"})
    server.process.wait(timeout=20)
    return times, answers


def size(result):
    return len(result["items"] if isinstance(result, dict) else result or [])


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("tsc", type=pathlib.Path, nargs="+")
    parser.add_argument("--on", default=",".join(FILES))
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--keys", type=int, default=20, help="how often to type and ask for errors, and as often for completions")
    a = parser.parse_args()
    cache = pathlib.Path(os.environ.get("BLOODY_TSC_CACHE") or pathlib.Path.home() / ".cache/bloody-tsc")
    programs = [p.absolute() for p in a.tsc]
    version = [subprocess.run([p, "--version"], capture_output=True, text=True).stdout for p in programs]
    different = False
    for name in a.on.split(","):
        project, file, word = FILES[name]
        times = [{s: [] for s in STEPS} for _ in programs]
        for _ in range(a.runs):
            for i, program in enumerate(programs):
                took, answers = session(program, (cache / "projects" / project).resolve(), file, word, a.keys)
                for s in STEPS:
                    times[i][s] += took[s]
                sums = [hashlib.sha256(json.dumps(r, sort_keys=True).encode()).hexdigest() for _, r in answers]
                if i == 0:
                    want, counts = sums, [size(r) for _, r in answers]
                elif version[i] == version[0] and sums != want:
                    different = True
                    print(f"{program.name}: other answers: {[(k, size(r), c) for (k, r), c, s, w in zip(answers, counts, sums, want) if s != w][:3]}")
                times[i]["found"] = {k: size(r) for k, r in answers}
        print(f"\n{name:12}" + "".join(f"{p.name:>14}" for p in programs))
        for s in STEPS:
            found = "  ".join(str(t["found"][s]) for t in times) if s != "MB" else ""
            print(f"{s:12}" + "".join(f"{(max if s == 'MB' else statistics.median)(t[s]):14.0f}" for t in times) + "   " + found, flush=True)
    sys.exit(different)


if __name__ == "__main__":
    main()
