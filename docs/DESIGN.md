# Design

How Go code becomes Blood code. The translator (`tools/go2blood`) and the runtime (`rt/`) both follow this page.

## Packages

| Folder | What | Edited by hand |
|---|---|---|
| `rt/` | Runtime: heap, strings, slices, maps, interfaces, threads, locks, files | yes |
| `overrides/` | Blood code that replaces Go functions the translator skips (`skip.txt` lists them) | yes |
| `tsc/` | Generated: the compiler, and the parts of Go's library that are plain Go (`strings`, `slices`, `strconv`...) | no |
| `tools/go2blood/` | The translator | yes |

Go package `internal/checker` becomes namespace `checker`. Go's library gets the prefix `go`: `go.strings`.
Names stay as in Go, so upstream code and ours can be searched side by side.

## Heap

- One range of 32 GiB at a fixed place, `rt.base()`: `0x40000000` on Linux, where it fits in the instruction itself, and
  `0x100000000000` on macOS and Windows, which keep the low 4 GiB for themselves. An **address** is a `u64` byte offset
  from there. A **handle** is a `u32`: the address divided by 8. Every object starts at a multiple of 8.
- The first 64 KiB are zero and read-only. So handle 0 is nil, reading through nil gives zeros, and writing through nil
  stops the program.
- New memory is always zero. `rt.zero<T>()` is the zero value of any type.
- Each thread allocates by moving a pointer in its own chunk. Nothing is freed one by one, except by a map that grows: its
  thread uses the old table again (`rt.recycle`), a large one for anything.
- What Go keeps on its stack, we keep in a **frame**: a part of the thread's own stack area that a function takes at its
  start and gives back at its end (`rt/frame.blood`). Go's compiler decides what may go there: `tools/escapes.sh` asks it
  and writes `tools/go2blood/stays.txt`, which must be made again for a new version of TypeScript or Go. The overlay
  packages are not in that list, so what they make goes to the heap. So does what is made for a `go` statement, or for a
  `defer` that can run many times: Go means the function that it wraps around such a call. `tools/compare.sh` asks for its
  own programs on the fly. With `POISON` in `rt/frame.blood`, a frame is filled with garbage at its end: run the suite with
  it after a change to this.
- From 64 KiB to `rt.DATA` (256 KiB) the runtime keeps its own state. The constants start at `rt.DATA`, and the zeroed
  global variables follow at the next multiple of 8.
- Generated functions say `needs { rt.Go }`. It bundles `std.Unsafe` and `rt.C` with `rt.Thread`, the handle of the
  thread's block, which is one hidden argument.
- Generated and runtime functions use `@overflow(wrap)`, because Go's integers wrap.

## Types

Every Go value is a plain `Copy` value in Blood. Structs are `@repr(C)`. The translator computes the same sizes.

| Go | Blood | Size, align |
|---|---|---|
| `bool`, `intN`, `uintN`, `floatN` | the same | the same |
| `int`, `uint`, `uintptr` | `i64`, `u64`, `u64` | 8, 8 |
| `string` | `rt.Str { v: u64 }`: address in the high 36 bits, length in the low 28, so each takes one instruction | 8, 8 |
| `[]T` | `rt.Slice<T> { off: u64, len: u32, cap: u32 }`: address of the first element. `off == 0` is nil | 16, 8 |
| `*T`, T a named struct | `TPtr { h: u32 }`, one type for each struct | 4, 4 |
| `*T`, any other T | `rt.Ptr<T> { h: u32 }` | 4, 4 |
| `map[K]V` | `rt.Map<K, V> { h: u32 }` | 4, 4 |
| `func(..) ..` | `rt.Func { v: u64 }`: `env << 32 | id`. `id == 0` is nil | 8, 8 |
| any interface | `rt.Iface { t: u32, k: u32, d: u64 }`. `t == 0` is nil | 16, 8 |
| `chan T` | `rt.Chan<T> { h: u32 }` | 4, 4 |
| `[N]T` | `[T; N]` | as in C |

- **Interfaces:** `t` is the number of the dynamic type. `d` holds the value if it fits in 8 bytes (handles, numbers,
  strings), else the handle of a copy. `k` says which: 0 plain bits, 1 a string, 2 the bits of an `f64`, 3 a copy,
  4 the handle of a map, which can't be compared.
  Methods are called through generated functions that `match` on `t`.
- **Functions:** `id` is the number of a function in the program, `env` the handle of its captured variables. For each
  signature the translator writes one function that calls by `match` on `id`. A small function that gets a function
  which the caller names, such as `core.Filter`, is copied for it and calls it directly
  ([`known.go`](../tools/go2blood/known.go)).
- **Generics:** one copy of a function or type for each set of types.
- **Embedded structs and fields whose address is taken** start at a multiple of 8, so that a handle can point to them.
- **Captured or address-taken local variables** live in the heap when they can change after the capture. Others are copied.
- **String literals and other constant data** are copied to the start of the heap at startup, so their addresses are constants.
- **Maps** know little about the types of their entries at run time: most of [`rt/map.blood`](../rt/map.blood) is written once for
  each type of keys, and gets the size of an entry as a number. A package variable that starts as a map with constants
  has its entries in the constant data.
- **Files of `//go:embed`**, such as TypeScript's library and its translated messages, stay packed in the program until they are
  read ([`pack.go`](../tools/go2blood/pack.go), [`rt/file.blood`](../rt/file.blood)). That saves 3 MB of the program and 2 ms of
  each start.

## Runtime interface

`addr` is an address, `h` a handle. All need `rt.Go` unless they only compute. Every type's default value is Go's zero
value: `rt.Slice<T> {}`.

A program is started, and goroutines are called, like [`tools/try_main.blood`](../tools/try_main.blood) does it: `main`
calls `rt.boot(constants, zeroed)`, loads its data and calls `rt.run()`. That calls the program's C function
`rt_call_func0(id, env, block)` on a thread with a stack of 4 GiB (address space, not memory): `id` 0 is the whole program,
any other a function value of type `func()`. The package of the program needs `Dep { name: "rt", allow_ffi: true }` and
`ffi: Ffi { symbols: ["rt_call_func0"] }`.

```
load<T>(addr) -> T            store<T>(addr, v)           zero<T>() -> T        load, store: aligned for T
alloc(bytes) -> h             copy_mem(dst, src, bytes)   addr(h) -> addr       handle(addr) -> h
load_u32, load_u64, store_u32, store_u64 (addr): any alignment
panic(msg: Str)               exit(code: i64)             print(fd, s: Str)     flush()
index(i, n) -> u64            the index, or Go's panic
shl(x, n)   shr(x, n)   div(a, b)   rem(a, b)             min_i64(a, b), max_f64, min_Str...
Ptr.new<T>(v) -> Ptr<T>       p.get()   p.set(v)   p.addr()   p.is_nil()

Str:   s.len() -> i64   s.at(i) -> u8   s.sub(from, to)   s.from(from)   s.concat(t)   concat3(a, b, c)
       concat_all(parts)   s.eq(t) -> bool   s.cmp(t) -> i64   s.addr()   s.is_empty()
       Str.lit(addr, len)  (a constant)   s.bytes() -> Slice<u8> (copy)   Str.from_bytes(b) (copy)
       Str.from_rune(r: i32)   s.rune_at(i) -> (i32, i64) (rune and its width)   Str.unsafe_of(b) (no copy)
       s.unsafe_bytes() (no copy)   s.runes()   Str.from_runes(r)   Str.of(a Blood str)   s.to_str()
Slice: s.len()   s.cap()   s.at(i) -> T   s.set(i, v)   s.addr(i)   s.sub(from, to)   s.from(from)
       s.sub3(from, to, max)   s.push(v) -> Slice<T>   s.push_all(t) -> Slice<T>   push_str(b, s)
       Slice.make<T>(len, cap)   slice_of<T>([a, b, c])   Slice.copy_from(dst, src) -> i64   copy_str(dst, s)
       s.clear()   s.is_nil()
Map:   Map.make<K, V>(hint)   m.get(k) -> V   m.get2(k) -> (V, bool)   m.has(k)   m.set(k, v)   m.delete(k)
       m.len()   m.clear()   m.is_nil()   m.lookup(k) -> addr (of the value, or 0)   m.place(k) -> addr (of the value, added if missing: `m[k] += 1` looks up once)
       iteration: m.first() -> i64   m.next(i) -> i64   (-1 ends)   m.key_at(i)   m.value_at(i)
       K implements rt.Key { parts(k) -> u64, part(k, i) -> Part }
Iface: i.is_nil()   iface_eq(a, b)
```

- **Strings compare with `s.eq(t)`.** A trait function in Blood may not need `Unsafe`, so `==` cannot read the heap: on a
  `Str` it does not compile. For the same reason a map key does not hash itself. It lists its parts, and the map hashes
  and compares those: `Part.of_bits(u64)`, `Part.of_str(s)`, `Part.of_f64(x)`. A struct key returns one part for each field.
- `s.addr(i)` of a slice is only good until the next `push`, as in Go.

```
go(f: Func)          processors() -> i64      max_running(n) -> i64 (GOMAXPROCS)      sleep(ns)
monotonic() -> i64   wall_clock() -> i64      (nanoseconds)
Chan:  Chan.make<T>(size)   c.send(v)   c.receive() -> T   c.receive2() -> (T, bool)   c.close()   c.len()   c.cap()   c.is_nil()
select: chan_ticket()   c.try_send(v) -> bool   c.try_receive() -> (ready, T, ok)   chan_wait(ticket)
        select_order(n) -> (first, step): the order to try n cases in, another one each time. n is a prime number
atomic_load_u32(addr), store, swap, cas, add, and, or, and the same for u64
mutex_lock(addr), rw_lock, rw_read_lock, group_add, group_wait, cond_wait... : each lock is one or two zeroed u32
```

- **Goroutines** are run by threads that stay. At most GOMAXPROCS goroutines run at once. One that waits for a lock, a
  channel, a wait group or a timer lets another one start, so waiting never blocks the program. If the system refuses another
  thread, the goroutine waits until one of the threads is free. If all of them wait, the program tries again for a minute, and then
  ends as Go does.
- An interface that holds a struct or an array points to a copy. The translator lists what each such type consists of
  (`gen.BOXES`), so that the runtime can compare and hash the copies: as keys of `map[any]` and `sync.Map`, and for `==`.
  The list also has the types that can't be compared: `==` and maps panic with their name, as in Go.
- Go panics on a bad index. So do `at`, `set` and `sub`: `rt.CHECK` turns the checks off for a release.
- A map walks in the order of insertion. Entries may be added or deleted during a walk, as Go allows.
- `push` grows as Go does (double up to 256, then by a quarter) and always moves to a new array, as in Go: code can see
  the difference when the old slice is still in use.

## Statements

| Go | Blood |
|---|---|
| `switch` | `match` on integer constants, else `if` chains |
| `break` inside a `switch` | a `loop` that runs once |
| `continue` in a loop with a post statement | the post statement is written before it |
| labels | a flag, tested after the inner loop |
| `defer` | in a program that recovers: the list of the thread, see below. Else `defer`; in a nested block with a flag, in a loop a list |
| `a, b = b, a` | through temporaries. What the places need is evaluated first: indexes, and variables that the same statement changes |
| shift by a variable | `rt.shl`, `rt.shr`: Go gives 0 for a large count |
| `a / b`, `a % b` | `rt.div`, `rt.rem`, unless `b` is a constant: Go panics on 0, and the lowest number / -1 is itself |
| `panic(..)` at the end of a function | `rt.panic(..)`, then a zero value is returned |
| `recover()` | see below |
| `x op= y` on a field | one load, one store |
| `for x := range f` | the loop body becomes a function. A `return` in it sets the results of the function around it. Go forbids calls of that function after the loop, so what it captures stays in the frame |

## The order in a statement

Go's compiler has two kinds of operations. Some it finishes where they stand, from left to right: calls, receives, `&&` and
`||`, `append`, `len`, slicing, assertions, copies into interfaces. All others wait for the end of the statement: reading
variables and memory, arithmetic, comparing. So `g(x.n, len(x.list), f())` has the length from before `f`, and the number
from after it. TypeScript's code depends on that. The compiler does it in `cmd/compile/internal/walk/order.go`, and
`order.go` here follows it, also where the language leaves the order open.

Blood goes from left to right. So a call that would run after something that Go does later moves into a `let` in front of the
statement, with all that Go finishes before it. If no later operand can change an earlier one, nothing moves.
`testdata/order2` has examples.

## Recover

Blood cannot unwind a stack. So a function that defers a call which recovers (`catches` in `recover.go`) runs its body in a
goroutine of its own and waits for it (`rt/recover.blood`):

- In a program with such a function, each thread has a list of its deferred calls, as function values. A function runs
  those that came after its start when it ends.
- A panic runs all of them on top of the stack where it happened, the newest first: those of the functions in between,
  then those of the function that waits. If one recovers, that function returns its results. If not, the panic goes on in
  its caller, or ends the program with the text of all panics that are not over.
- The text of a panic comes from `Error()` or `String()` of its value. As in Go, they are called when it is clear that
  nobody recovers.
- The goroutine that panicked then sleeps forever.
- `recover()` only works in the function that was deferred, not in one that it calls: a function with a `recover()` first
  asks the runtime for the panic that it was deferred for (`rt.direct`).
- **Not translated**, and reported: a function that recovers and is used as a value, and a deferred call of an interface
  method that recovers. The caller could not know it.
- In a program that never recovers, a panic ends the program at once, without the deferred calls.
- The runtime's own errors, such as a bad index, are values of type `runtime.Error` for `recover`.
- Reading through nil gives zeros, so it does not panic. A failed index, a division by 0 and `panic(v)` do.

A call of such a function costs one goroutine. A deferred call costs two memory writes and a call through the table of
functions.

## Initialization

- Packages start in the order of Go's linker: of those whose imports are done, the first one by path (`initorder.go`).
- A package variable that nobody reads is left out, unless its value is computed with an effect: a store that the program
  can see, a panic (`panic(v)`, a division by 0), or a call that the translator can't look into (`effects.go`).

## What cannot be translated

`tools/translate.sh` lists each place that it cannot translate, and each type error in the packages that are used, and then
fails. `-lenient` turns that off, for work on a part of a program: `tools/try.sh` uses it. Such a place is, for example, a
`goto` that crosses another one: `goto A`, then `goto B`, then the labels `A` and `B`.

## The system

One translated program is for all systems: `runtime.GOOS` is a variable, set at the start. The Go packages in
`tools/go2blood/overlay` (`os`, `syscall`, `time`...) call `rt/native_os.blood`, and only the runtime asks which system it is.

- **Errors** are minus Linux's number, on every system. Codes without such a number are `0x10000` plus the system's own.
- **Everything that can block** is between `leave()` and `enter()`, so another goroutine runs meanwhile. On
  Linux and macOS a pipe is read and written in parts, and only when it is ready: closing it ends the wait, as in Go.
- **Sockets** have a path as their address. On Windows they are named pipes (`rt/pipe_windows.blood`).
- **Standard output and error** have a buffer. It is written out when the program waits, ends, or writes to the other
  stream, and at the latest with the first text after 20 ms.
- **Signals** are blocked in all threads. The first thread has nothing else to do and waits for them (`sigwait`), so no
  code runs in the middle of other code.
- **Watching files** is Go's own code for inotify (Linux) and kqueue (macOS), and ours for `ReadDirectoryChangesW`
  (Windows). Go itself prefers fanotify and FSEvents. kqueue needs an open file for every watched one. The restart of a tsc that has
  grown too large is [below](#--watch-starts-again).

What differs from Go:

- `ReadAt` and `WriteAt` move the position of the file. `FileInfo.Sys()` is nil. There is no `os.Link`.
- A FIFO or a terminal opened by its path keeps its place among the running goroutines while it waits.
- Errors of writes to standard output are lost, except for a closed pipe.
- A new program gets at most three files on Windows.
- On Windows closing a pipe ends the wait only for a named one. Another pipe stays open until the read or write has ended.

### The end of a process

Linux takes the memory of a process back page by page when it ends: 35 ms after a small project, 330 ms after VS Code, and
whoever started tsc waits for that. So before the exit `rt/exit.blood` starts a child that shares the memory and ends after
tsc, in the background. It is there for as long as the memory takes to give back. tsc doesn't do that with less than 16 MB, on
Linux before 5.9, or where process 1 might not take note of the child's end (most containers). A supervisor that has asked
Linux for orphaned processes (`PR_SET_CHILD_SUBREAPER`) gets the child too, and has to wait for it like for any other.

### `--watch` starts again

What a build puts into the heap stays there, about 170 MB for each rebuild of typeorm (500 files). So a tsc that watches
starts itself again when a file has changed and it uses more than 2 GB and more than twice what the first build left. That
takes the place of the rebuild and costs as much as the first build. The code is `restart.go` in the overlays of
`execute/tsc` and `execute/watchmanager`.

- **Linux and macOS:** `exec`, so the process id, the terminal and Ctrl+C stay the same.
- **Windows** has no `exec`. There the first process only waits, from the start of `--watch` on. The one that watches starts
  the next one and passes its process id on in its exit status (`0x40000000` plus the id). When the first process is ended, the
  other one ends too.
- The new process gets the list of watched directories in the variable `BLOODY_TSC_WATCH` and watches them before it reads
  any file. So no change is lost. It removes the variable at once.

What a user can notice, compared with Go:

- That rebuild writes all output files again, not only the changed ones, unless the project is `incremental` or built with `-b`.
- It takes as long as the first build. The messages are the same.
- With `--runExternalCode` tsc never starts again: the processes of content mappers would stay behind.
- If the config file breaks in the few milliseconds between the change and the new start, tsc ends with the error instead of
  waiting for the next change.
- `BLOODY_TSC_WATCH_LIMIT` (bytes) sets another limit. It is for tests, and tsc then says on standard error when it starts again.

### The language server is replaced

An editor asks for the messages of a file after every key, and each time there is a new program with new type checkers.
That memory is never given back, so a server alone would grow without end. So `tsc --lsp` is more than one process. The first
one, the front, has the connection to the editor and passes the messages on to the second one, the server. A server that is
too large goes away, and another one takes its place. There are two ways. The editor sees one server that never stops.

**A copy of a picture**, on Linux and macOS (`lsp/picture.go`, `rt/fork.blood`):

1. After the first answer, when the server has nothing to do for a moment, it stops for good. It is the picture of a server
   that knows the project. A copy of it (`fork`) goes on with the same input and output. The two share all memory that
   neither of them changes. Of VS Code's 1.4 GB, 40 edits and completions change some 65 MB.
2. When the copy has grown by 128 MB, it waits for such a moment again. It writes to a pipe what is different now: the open
   files with their text, which files have changed on the disk, and what it had already read of the next messages. Then it ends.
3. The picture sees that and starts the next copy, which reads the pipe and then goes on with the editor's messages. The
   next edit in VS Code takes some 25 ms longer than the others, and nothing is loaded again.

- To know that nothing is in the middle of its work, the server sends `bloody/pause` to the front and gets it back. What came
  before that has been read by then. If only the goroutines that never end are left (`isQuiet`), the loops stop. Else it goes
  on and tries again after the next answer.
- A copy has only the goroutine that called `fork`. It starts the ones that never end again (`wakeUp`). The time that the
  picture stood still doesn't count for timers.
- When the server knows an eighth more files or names to import than its picture, another project was opened, or the first
  completion has made the index for imports. Then it stops and is the next picture itself. It does the same instead of step 2
  if it can't tell what has changed: it has registered something else with the editor, the settings are different, or more
  than 1,000 files are.
- The picture waits for its copy, ends with the same status, and passes signals on. If the picture is gone, its copy goes on
  alone.
- Add up the *proportional* sizes (`Pss` in `/proc/PID/smaps_rollup`) to see how much memory all of them need. Most tools show
  shared memory once for each process.
- `BLOODY_TSC_SERVER_GROWTH` sets the 128 MB, in bytes, for `tools/ci/server.py`. With 0 there are no pictures.

Other limits, on a Ryzen 9 7900X (December 24, 2026), with 40 edits in Excalidraw and 60 in VS Code:

| Growth | Excalidraw | | VS Code | |
|---|--:|--:|--:|--:|
| 64 MB | 218 MB | 6.2 s of processor time | 1882 MB | 9.0 s |
| 128 MB | 282 MB | 6.0 s | 1928 MB | 8.3 s |
| 256 MB | 415 MB | 5.9 s | 2057 MB | 8.0 s |

**A new server that starts from nothing**, on Windows, which has no `fork`, and where there is no picture. The front starts it
when the old one is too large (512 MB, or twice what it used after the first answer if that is more). For a moment there are
two that know the project, which needs the most memory.

1. The new server gets the editor's `initialize` message and settings again. The old one lists the open files with their text
   (`bloody/documents`), and the new one gets them as `textDocument/didOpen`. Meanwhile the old one still answers.
2. Everything that the editor tells from now on, such as edits, goes to both.
3. The new server gets the editor's last request for messages. When it has answered, it knows the project, and all further
   requests go to it (`bloody/serve`). Only now does the editor hear what it has registered: before, it could have failed.
   When the editor has done that, the old one takes back what it has registered (`bloody/retire`), finishes its requests
   and ends. If the editor refuses, what the old one has registered stays.

The front is the package `lsp/front`, and what a server does for it is in `lsp/replaced.go`.

- The front must not grow itself, so it uses its buffers again and only looks for the id, the method and the parameters of a message.
  About 1 KB stays for each edit and 20 KB for each server.
- The front and the servers write to standard output without the runtime's buffer (`File.Direct`). What is in the buffer is
  written by the goroutine that waits next. That could be the one that reads, and an editor that doesn't read for a while
  would stop it.
- Each server has its own queue, so one that doesn't read can't stop the others.
- Each server has a million numbers for its own requests, and its number in the ids of what it registers and of its progress.
- A server with few edits is large because the project is: its limit grows instead.
- A server with API clients is not replaced, because they are connected to its process. If one comes during a replacement, the
  server says so (`bloody/keep`), and the new one ends.
- If the new server crashes or hangs, the editor doesn't notice. The old one goes on and asks again later.
- If a server crashes, the front ends with its status, and the editor starts it again as usual.
- `BLOODY_TSC_SERVER_LIMIT` sets the limit in bytes, for `tools/ci/server.py`.

## Speed

Seconds of processor time for one check on one thread, on a Ryzen 9 7900X (December 23, 2026):

| Project | `tsc` 7.1.2 | bloody-tsc | tsc-rs 0.9.0 |
|---|--:|--:|--:|
| T3 Code web | 5.76 | 2.28 | 2.46 |
| Effect | 5.22 | 2.15 | 2.16 |
| VS Code | 24.51 | 9.53 | 5.94 |
| Sentry | 17.17 | 6.50 | 4.07 |
| Excalidraw | 2.10 | 0.79 | 0.51 |

We are as fast as tsc-rs where most of the work is making types from generic ones, and 1.6 times slower in the other
projects. What keeps us from its speed there:

- **It does less.** tsc-rs has a long list of small shortcuts. We took those that paid off here: each
  [patch](../patches) says what it changes and where the idea is from. A plain build of ours executes 1.4 times as many
  instructions.
- **Memory.** We need 1.25 times as much for VS Code and 1.6 times for Sentry, because nothing is given back before the end. More
  memory means more waiting for it. No single user of memory is above 5 %.
- **Waiting for hash tables.** The slots of the large tables (relations and instantiations) are not in the processor's cache.
  On Sentry that is about 4 % of the time. A table with smaller entries gained less than 1 %.
- **Threads.** A goroutine that waits is a sleeping thread, which costs more than in Go. So no more of them may wait than
  needed: patches 50 to 53 and 60.

With all threads, the time is that of the slowest of four checkers. Go divides the files between them, and with other
parts the counts of types would not be Go's.

**Two builds of nearly the same code can differ by 4 %.** Version 0.2.0 needs 2 to 4 % more processor time than 0.1.0. A plain
build of it executes 0.4 % more instructions, and one with a profile 0.3 % more. But the program grew from 13 to 20 MB with
the language server, and code that runs often lies elsewhere: it isn't in the first cache 5.5 % more often. So compare
instructions (`callgrind`) before you look for a slower function. LTO as one part (`--lto full`) didn't help.

Blood 0.0.21 made up for most of it. The same code needs 3 to 4 % less processor time than with 0.0.19, and the program is 13 to
17 % smaller. Small functions now go into the branches of a large `match`
([issue 1308](https://github.com/anomalyco/blood/issues/1308)), which may be the reason.

What we tried and dropped: a flag for types in a branch of a conditional type, small entries in the relation table, spinning longer
before a thread sleeps.

## Size

The program is 17 MB. Go's `tsc` has 43 MB and does the same. 12 MB are code, and 4.6 MB constants, such as the library
files (compressed), the messages and the tables of types. With Blood 0.0.19 it was 20 MB, 6 MB of them for the language server
and the API.

What we tried and dropped (December 23, 2026):

| | Saves | |
|---|--:|---|
| A lower limit for inlining | 3 % | 0.5 to 1 % slower |
| Functions that never ran while learning are built for size (`-pgo-cold-func-opt=minsize`) | 3 % | Needs options that Blood can't pass on to LLVM |
| The same functions are left out of the profile | -1 % | |
| `getTypeOfSymbol` isn't copied 35 times into one function | 0.3 % | LLVM copies others instead |

## Type information

`reflect` (an overlay) reads one table, `reflect.types`, which the translator writes as constant data
(`rtti.go`): one entry for each type that gets into an interface, and for each type that those mention. The number of a
type in an `rt.Iface` is its index there. A program that never reaches the table has none.

- `reflect.Value` is a type, flags, and either an address or the bits of the value. Everything that works on typed memory
  (maps, channels, equality, calls) goes through functions that the translator writes for the types that need them.
- **Fields with a `json` tag, and those that have methods only on their pointer, start at a multiple of 8** in a program with
  that table, because the code that reads JSON takes their address. Of the types that matter for speed only `core.Tristate`
  is affected.
- An element of a slice may be at any address. `Value.Addr` of such an element works, but the pointer can't be turned into
  an interface or an `unsafe.Pointer`: that panics.
- **Methods by name:** the translator looks at the argument of `MethodByName`, a constant or the constant start of a sum, and
  keeps the methods that it can mean (`byname.go`). The table lists only those, so `NumMethod` counts only those.
- **Missing:** new types at run time (`StructOf`, `FuncOf`).

A profile (`--pprofDir`) has one entry, with the time or memory of the whole program: nothing watches it while it runs.

`fmt`, `errors`, `strconv` and `encoding/json/v2` are Go's own source, translated.

## Go's unit tests

`tools/gotest.sh internal/semver` translates a package with its `_test.go` files (flag `-tests`), builds one optimized
program, and compares the verdicts of all tests and subtests with those of real Go. Without arguments it does that for all
packages in [`tools/gotest.txt`](../tools/gotest.txt), as one program. The language server's own tests are a program of
their own: `tools/gotest.sh internal/fourslash/tests` (8 GB of memory and four minutes to build, 10 seconds to run).

- A process runs 20 tests. If one of them panics or never ends, those without a verdict run again, each alone.
- `testing`, `gotest.tools/v3/assert` and a part of `go-cmp` are overlays. `t.Fatal` marks the test as failed and never
  returns: its goroutine sleeps.
- `testing/synctest` gives a test a clock of its own, which jumps ahead when all goroutines wait (`rt/bubble.blood`). The
  whole program is in the bubble: `t.Parallel` does nothing, so no other test runs meanwhile.
- [`leave-out.txt`](../tools/go2blood/leave-out.txt) names the tests that can't pass here, with the reason.
