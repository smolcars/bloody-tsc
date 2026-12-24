#!/usr/bin/env python3
"""Edits a file in the language server of a tsc until the server is replaced several times, and checks that every answer
is right and that the editor can't tell.
    python3 tools/ci/server.py out/tsc"""
import json
import os
import pathlib
import queue
import socket
import subprocess
import sys
import tempfile
import threading
import time

SERVERS = 3
LEAST = 100
MOST = 3000
LIMIT = 40_000_000  # Bytes: a server is too large after some twenty edits on Linux, and a hundred on Windows.


class Editor:
    def __init__(self, program, folder, limit):
        env = dict(os.environ, BLOODY_TSC_SERVER_LIMIT=str(limit))
        self.process = subprocess.Popen([program, "--lsp", "--stdio"], cwd=folder, env=env,
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        self.lock = threading.Lock()
        self.answers = {}
        self.registered = {}  # id: method
        self.owners = set()  # The numbers of the servers that have registered something
        self.problems = []
        self.number = 0
        self.reads = threading.Event()  # Cleared, the editor doesn't read.
        self.reads.set()
        self.reader = threading.Thread(target=self.read, daemon=True)
        self.reader.start()

    def write(self, message):
        if message.get("params", 0) is None:
            del message["params"]
        body = json.dumps({"jsonrpc": "2.0", **message}).encode()
        with self.lock:
            self.process.stdin.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
            self.process.stdin.flush()

    def read(self):
        try:
            self.read_all()
        except Exception as error:
            self.problems.append(f"can't read what came: {error!r}")
        for waiting in list(self.answers.values()):
            waiting.put({"error": "the server ended"})

    def read_all(self):
        out = self.process.stdout
        while header := out.readline():
            length = int(header.split(b":")[1])
            while out.readline() != b"\r\n":
                pass
            message = json.loads(out.read(length))
            self.reads.wait()
            if "method" not in message:
                waiting = self.answers.pop(message["id"], None)
                if waiting is None:
                    self.problems.append(f"an answer that nobody asked for: {message}")
                else:
                    waiting.put(message)
                continue
            if message["method"] == "client/registerCapability":
                # Editors do it later, and go on reading meanwhile.
                threading.Timer(0.05, self.told, [message]).start()
            else:
                self.told(message)

    def told(self, message):
        method, params = message["method"], message.get("params")
        if method.startswith("bloody/"):
            self.problems.append(f"not for the editor: {method}")
        elif method == "client/registerCapability":
            for r in params["registrations"]:
                if r["id"] in self.registered:
                    self.problems.append(f"registered twice: {r['id']}")
                self.registered[r["id"]] = r["method"]
                self.owners.add(int(r["id"].partition("#")[2] or 0))
        elif method == "client/unregisterCapability":
            for r in params["unregisterations"]:
                if self.registered.pop(r["id"], None) != r["method"]:
                    self.problems.append(f"was not registered: {r}")
                elif r["method"] not in self.registered.values():
                    self.problems.append(f"nobody has registered this now: {r}")
        if "id" in message:
            result = [None] * len(params["items"]) if method == "workspace/configuration" else None
            self.write({"id": message["id"], "result": result})

    def owner(self):
        """The number of the server whose registrations are there, by the ends of the ids. -1 if it isn't exactly one."""
        numbers = {int(i.partition("#")[2] or 0) for i in list(self.registered)}
        return numbers.pop() if len(numbers) == 1 else -1

    def tell(self, method, params):
        self.write({"method": method, "params": params})

    def ask(self, method, params):
        self.number += 1
        # Editors use both numbers and strings.
        number = self.number if self.number % 2 else f'"{self.number}\\'
        waiting = self.answers[number] = queue.Queue()
        self.write({"id": number, "method": method, "params": params})
        return waiting

    def answer(self, waiting):
        message = waiting.get(timeout=60)
        if "error" in message:
            sys.exit(f"error: {message['error']}")
        return message["result"]


def check_api(editor, folder):
    """Asks something as a program that uses the compiler's API through the editor. The server stays while it's connected."""
    path = editor.answer(editor.ask("custom/initializeAPISession", {}))["pipe"]
    if os.name == "nt":
        pipe = open(path, "r+b", buffering=0)
    else:
        connection = socket.socket(socket.AF_UNIX)
        connection.connect(path)
        pipe = connection.makefile("rwb", buffering=0)
        connection.close()
    with pipe:
        for number in range(1, 4):
            body = json.dumps({"jsonrpc": "2.0", "id": number, "method": "initialize"}).encode()
            pipe.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
            length = int(pipe.readline().split(b":")[1])
            pipe.readline()
            answer = b""
            while len(answer) < length:
                piece = pipe.read(length - len(answer))
                if not piece:
                    sys.exit("the server ended the connection of an API client")
                answer += piece
            answer = json.loads(answer)
            if answer["id"] != number or not folder.samefile(answer["result"]["currentDirectory"]):
                editor.problems.append(f"a wrong answer to an API client: {answer}")


def open_file(program, folder, uri, text, limit):
    """An editor that has opened a file."""
    editor = Editor(program, folder, limit)
    editor.answer(editor.ask("initialize", {
        "processId": os.getpid(), "rootUri": folder.as_uri(),
        "workspaceFolders": [{"uri": folder.as_uri(), "name": "test"}],
        "capabilities": {
            "textDocument": {"diagnostic": {}, "hover": {"contentFormat": ["plaintext"]}},
            "window": {"workDoneProgress": True},
            "workspace": {"configuration": True, "didChangeWatchedFiles": {"dynamicRegistration": True}},
        },
    }))
    editor.tell("initialized", {})
    editor.tell("textDocument/didOpen",
                {"textDocument": {"uri": uri, "languageId": "typescript", "version": 1, "text": text}})
    return editor


def check_front(program, folder):
    """The process that talks to the editor stays small, and still reads when the editor doesn't."""
    uri = (folder / "large.ts").as_uri()
    editor = open_file(program, folder, uri, "let n = 0;\n" + "// Two megabytes\n" * 120_000, LIMIT)
    pid = editor.process.pid

    def edit(version):  # Of the file at uri
        editor.tell("textDocument/didChange", {
            "textDocument": {"uri": uri, "version": version},
            "contentChanges": [{"range": {"start": {"line": 0, "character": 8}, "end": {"line": 0, "character": 9}},
                                "text": str(version % 10)}]})

    version, sizes = 1, {}
    while 15 not in sizes and version < MOST:
        version += 1
        edit(version)
        editor.answer(editor.ask("textDocument/diagnostic", {"textDocument": {"uri": uri}}))
        if sys.platform == "linux":
            size = int(pathlib.Path(f"/proc/{pid}/statm").read_text().split()[1]) * os.sysconf("SC_PAGE_SIZE")
            sizes.setdefault(editor.owner(), size)
        elif version == 100:
            break
    if sys.platform == "linux":
        # Once, its buffers become as large as they have to be: some 5 MB.
        grown = (sizes.get(15, 1 << 40) - sizes.get(3, 0)) / 12 / 1e6
        if grown > 1:
            editor.problems.append(f"the front grows by {grown:.1f} MB with each server: {sizes}")

    uri = (folder / "small.ts").as_uri()
    editor.tell("textDocument/didOpen",
                {"textDocument": {"uri": uri, "languageId": "typescript", "version": 1, "text": "let n = 0;\n"}})
    editor.reads.clear()
    writer = threading.Thread(target=lambda: [edit(i) for i in range(2, 8002)], daemon=True)
    writer.start()
    writer.join(timeout=20)
    if writer.is_alive():
        sys.exit("the server doesn't read while the editor doesn't")
    editor.reads.set()
    hover = editor.answer(editor.ask("textDocument/hover", {"textDocument": {"uri": uri}, "position": {"line": 0, "character": 4}}))
    if "let n: number" not in json.dumps(hover):
        editor.problems.append(f"after many edits hover says {hover}")
    editor.answer(editor.ask("shutdown", None))
    editor.tell("exit", None)
    editor.process.wait(timeout=20)
    if editor.problems:
        sys.exit("\n".join(editor.problems))


def main():
    program = str(pathlib.Path(sys.argv[1]).resolve())
    with tempfile.TemporaryDirectory() as folder:
        folder = pathlib.Path(folder).resolve()
        (folder / "tsconfig.json").write_text('{"compilerOptions": {"strict": true, "noEmit": true}}')
        (folder / "other.ts").write_text("export const other = 1;\n")
        text = 'import { other } from "./other";\nconst é = "\\"}{";\nlet x: string = other;\nlet n0 = 0;\n'
        (folder / "main.ts").write_text("// What is on the disk doesn't matter.\n")
        uri = (folder / "main.ts").as_uri()
        check_front(program, folder)
        editor = open_file(program, folder, uri, text, LIMIT)
        check_api(editor, folder)
        document = {"textDocument": {"uri": uri}}
        slowest = 0
        for n in range(1, MOST + 1):
            owner = editor.owner()
            if n > LEAST and owner >= SERVERS - 1:
                break
            # The name gets one more digit, or another number: "n12" is wrong if one edit is lost or happens twice.
            old = len(f"n{n - 1}")
            editor.tell("textDocument/didChange", {
                "textDocument": {"uri": uri, "version": n + 1},
                "contentChanges": [{"range": {"start": {"line": 3, "character": 4}, "end": {"line": 3, "character": 4 + old}},
                                    "text": f"n{n}"}],
            })
            if n % 10 == 0:
                # A file that isn't open changes on the disk.
                kind = "string" if n % 20 == 0 else "number"
                (folder / "other.ts").write_text(f"export const other: {kind} = null!;\n")
                editor.tell("workspace/didChangeWatchedFiles", {"changes": [{"uri": (folder / "other.ts").as_uri(), "type": 2}]})
            start = time.monotonic()
            # All at once, as editors do it
            questions = [editor.ask("textDocument/diagnostic", document) for _ in range(3)]
            hover = editor.ask("textDocument/hover", {**document, "position": {"line": 3, "character": 5}})
            text = json.dumps(editor.answer(hover))
            if f"let n{n}: number" not in text:
                sys.exit(f"edit {n}: hover says {text}")
            want = [] if n >= 20 and n // 10 % 2 == 0 else [2322]
            for question in questions:
                codes = [item["code"] for item in editor.answer(question)["items"] if item["severity"] == 1]
                if codes != want:
                    sys.exit(f"edit {n}: messages {codes} instead of {want}")
            slowest = max(slowest, time.monotonic() - start)
        else:
            editor.problems.append(f"after {MOST} edits not registered by server {SERVERS} or a later one: {editor.registered}")
        editor.answer(editor.ask("shutdown", None))
        editor.tell("exit", None)
        status = editor.process.wait(timeout=20)
        editor.reader.join(timeout=20)
        if editor.reader.is_alive():
            editor.problems.append("a server that is still there keeps the output open")
        time.sleep(0.2)  # For what the editor does later
        if len(editor.owners) <= max(editor.owners, default=0):
            editor.problems.append(f"only these servers have taken over: {editor.owners}")
        if editor.problems or status != 1:  # As with Go's tsc
            sys.exit("\n".join([*editor.problems, f"exit status {status}"]))
        print(f"{n - 1} edits, {len(editor.owners)} servers, the slowest edit took {slowest * 1000:.0f} ms")


main()
