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

- One range of 32 GiB at the fixed address `rt.BASE`. An **address** is a `u64` byte offset from `BASE`. A **handle** is
  a `u32`: the address divided by 8. Every object starts at a multiple of 8.
- The first 64 KiB are zero and read-only. So handle 0 is nil, reading through nil gives zeros, and writing through nil
  stops the program.
- New memory is always zero. `rt.zero<T>()` is the zero value of any type.
- Each thread allocates by moving a pointer in its own chunk. Nothing is freed one by one.
- Generated functions say `needs { rt.Go }`. It bundles `std.Unsafe` with `rt.Thread`, the address of the thread's block.
  It costs nothing at run time.
- Generated and runtime functions use `@overflow(wrap)`, because Go's integers wrap.

## Types

Every Go value is a plain `Copy` value in Blood. Structs are `@repr(C)`. The translator computes the same sizes.

| Go | Blood | Size, align |
|---|---|---|
| `bool`, `intN`, `uintN`, `floatN` | the same | the same |
| `int`, `uint`, `uintptr` | `i64`, `u64`, `u64` | 8, 8 |
| `string` | `rt.Str { v: u64 }`: address in the low 36 bits, length in the high 28 | 8, 8 |
| `[]T` | `rt.Slice<T> { off: u64, len: u32, cap: u32 }`: address of the first element. `off == 0` is nil | 16, 8 |
| `*T`, T a named struct | `TPtr { h: u32 }`, one type for each struct | 4, 4 |
| `*T`, any other T | `rt.Ptr<T> { h: u32 }` | 4, 4 |
| `map[K]V` | `rt.Map<K, V> { h: u32 }` | 4, 4 |
| `func(..) ..` | `rt.Func { id: u32, env: u32 }`. `id == 0` is nil | 8, 4 |
| any interface | `rt.Iface { t: u32, _p: u32, d: u64 }`. `t == 0` is nil | 16, 8 |
| `chan T` | `rt.Chan<T> { h: u32 }` | 4, 4 |
| `[N]T` | `[T; N]` | as in C |

- **Interfaces:** `t` is the number of the dynamic type. `d` holds the value if it fits in 8 bytes (handles, numbers,
  strings), else the handle of a copy. Methods are called through generated functions that `match` on `t`.
- **Functions:** `id` is the number of a function in the program, `env` the handle of its captured variables. For each
  signature the translator writes one function that calls by `match` on `id`.
- **Generics:** one copy of a function or type for each set of types.
- **Embedded structs and fields whose address is taken** start at a multiple of 8, so that a handle can point to them.
- **Captured or address-taken local variables** live in the heap when they can change after the capture. Others are copied.
- **String literals and other constant data** are copied to the start of the heap at startup, so their addresses are constants.

## Runtime interface

`addr` is an address, `h` a handle. All need `rt.Go` unless they only compute.

```
load<T>(addr) -> T            store<T>(addr, v)           zero<T>() -> T
alloc(bytes) -> h             copy_mem(dst, src, bytes)   panic(msg: Str)        exit(code: i64)
Ptr.new<T>(v) -> Ptr<T>       p.get()   p.set(v)

Str:   s.len() -> i64   s.at(i) -> u8   s.sub(from, to) -> Str   s.concat(t) -> Str   ==   s.cmp(t) -> i64
       Str.lit(addr, len)  (a constant)   s.bytes() -> Slice<u8> (copy)   Str.from_bytes(b) (copy)
       Str.from_rune(r: i32)   s.rune_at(i) -> (i32, i64) (rune and its width)   Str.unsafe_of(b) (no copy)
Slice: s.len()   s.cap()   s.at(i) -> T   s.set(i, v)   s.addr(i)   s.sub(from, to)   s.sub3(from, to, max)
       s.push(v) -> Slice<T>   s.push_all(t) -> Slice<T>   Slice.make<T>(len, cap)   Slice.copy(dst, src) -> i64
       s.is_nil()
Map:   Map.make<K, V>(hint)   m.get(k) -> V   m.get2(k) -> (V, bool)   m.set(k, v)   m.delete(k)   m.len()   m.clear()
       iteration: m.first() -> i64   m.next(i) -> i64   (-1 ends)   m.key_at(i)   m.value_at(i)
       K implements rt.Key { hash(k) -> u64, same(a, b) -> bool }
Iface: i.is_nil()   ==  (the translator writes the comparison of values that are not plain bits)
```

- Go panics on a bad index. So do `at`, `set` and `sub`: `rt.CHECK` turns the checks off for a release.
- A map walks in the order of insertion. Entries may be added or deleted during a walk, as Go allows.
- `push` grows as Go does (double up to 256, then by a quarter), and extends in place when the slice ends at the thread's
  allocation pointer.

## Statements

| Go | Blood |
|---|---|
| `switch` | `match` on integer constants, else `if` chains |
| `break` inside a `switch` | a `loop` that runs once |
| `continue` in a loop with a post statement | the post statement is written before it |
| labels | a flag, tested after the inner loop |
| `defer` | `defer`. If it sits in a nested block: a flag, and one `defer` at the top |
| `a, b = b, a` | through temporaries |
| shift by a variable | `rt.shl`, `rt.shr`: Go gives 0 for a large count |
| `panic(..)` at the end of a function | `rt.panic(..)`, then a zero value is returned |
| `x op= y` on a field | one load, one store |
| `for x := range f` | the loop body becomes a function |
