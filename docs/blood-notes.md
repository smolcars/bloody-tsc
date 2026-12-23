# Blood notes

Things in Blood 0.0.19 that surprised us, and what we do about each.

- **A package that uses `rt` needs `Dep { name: "rt", allow_ffi: true }`.** Without it the checker refuses every function
  of `rt` and says that `rt` declares no `ffi`, which is not the cause.
- **A package folder may not be a symbolic link.** The checker says so and stops.
- **`Ptr.read` and `MutPtr.write` test for null**, and LLVM drops the test only if it can prove that the address is not 0.
  It can for `BASE + handle * 8` with a `u32` handle. It cannot for `BASE +` an unknown `u64`. So `Slice.start` masks the
  offset with 36 ones, which is one cheap instruction: a loop that only adds up a slice ran 37% faster, other code the same.
  A refined type or a `requires` tells LLVM nothing. The checks that are left cost 3.8% of the time
  ([issue 1309](https://github.com/anomalyco/blood/issues/1309)).
- **A small function stays out of line where it is called in an arm of a large `match`.** LLVM takes such a call for a rare
  one. A higher limit would save 6% of the time, but Blood has no setting for it
  ([issue 1308](https://github.com/anomalyco/blood/issues/1308)). `@inline` changes nothing there. `@inline(always)` works, but
  on all small functions it made the compiler twice as large and no faster.
- **Functions of a trait may not have `needs`.** So no trait function can read the heap: `Str` has `eq`, not `==`, and a map
  key lists its parts instead of hashing itself.
- **`copy` is a reserved name.** Hence `Slice.copy_from`.
- **Atomics work on fields of type `Atomic<T>`, not on addresses.** We store a pointer and a length in the heap at startup
  and read them back as a slice of `Atomic<u32>` over the whole heap. A generic function over `Atomic<T>` is refused, so
  there is one function for each width.
- **A `@repr(C, union)` holds plain C data only**: numbers, raw pointers, C structs.
- **A `match` without a missing case still ends in a trap instruction** if the value came from raw memory. There is no way
  to say "this cannot happen" to LLVM.
- **A `@c_fn` function is left out of the program unless something asks for its address**, with `@c_symbol("name") fn f() ->
  std.ffi.CFn<u64>` in an `extern service`. This also works across packages. Its name must be in `ffi.symbols`. Calling it
  from Blood is refused if it has a `provide`.
- **`x.main` is the start of a program** in every namespace, and nothing may call it. The translator writes `main_`.
- **`provide { std.sys.Host }` is how a program gets its arguments.** There is no separate layer for the environment.
- **`blood test` in development mode does not link with GNU ld** ("TLS definition ... mismatches non-TLS reference"). It needs `lld`. Without it,
  use `blood test --release`.
- **A benchmark must store something between two calls.** Functions without effects are moved out of the loop, and the loop
  then measures nothing.
- **Files that end in `_spec.blood`, `_test.blood` or `_tests.blood` are tests.** `blood check` reads them, `blood build`
  leaves them out and then says that their names are not bound. The same goes for everything in a folder named `tests`.
- **An `else if` chain of 200 parts is refused** (`nesting exceeds maximum resolve depth`): each `else` counts as one level.
- **A build needs `--lto full`.** `--release` alone compiles packages apart, and even `MutPtr.read` stays a call. With it the
  translated parser went from 3.6 s to 0.93 s, and the Go one takes 1.21 s.
- **The name of a type must start with a capital letter.** `x.f()` does not find the functions of `fooPtr` if it is
  declared in another namespace, and finds those of `FooPtr`.
- **`a.Name.Field()` with two capitals is read as a function of the type `Name`**, also if `a.Name` is a constant.
  Parentheses do not help; `a.NameType.Field(a.Name)` does.
- **Inside a function of a type, `f()` finds `Type.f` before the `f` of the namespace.** So generated calls have full names.
- **`clone` can't be the name of a function of a type**: every type has one.
- **Implementations of a trait for `[T; N]` need one for each N**, in the package of the trait.
- **No unwinding.** A trap ends the program, and `fails` must be in the type of every function on the way. Go's `recover`
  therefore uses a second stack: see [DESIGN.md](DESIGN.md#recover).
- **A `loop` without `break` or `return` is refused** (`infinite_loop_without_type`). `while true { .. }` works.
- **An array literal can't repeat zero times** (`[x; 0]`), but `[]` works for every array of length 0.
- **`if std.os.target() is .Windows { .. }` leaves out the branch for other systems.** So one function can call C functions
  that only one system has. All their names must be in `ffi.symbols`. A branch on anything else is kept, and does not link.
- **`blood build --target x86_64-pc-windows-msvc --emit ir`** (or `aarch64-apple-darwin`) finds what does not compile for the other
  systems, in seconds and without their linkers.
- **A closure can't be a local variable.** Write a function.
- **A string constant of more than 8 MiB breaks the checker** (`inconsistent access input for 7:27783`), without a place in
  the source. So does an array constant of 470,000 numbers; 350,000 work. A file of more than 16 MiB breaks the build
  (`cannot resolve native inputs for app.main`), while `blood check` accepts it. The translator writes string literals in
  parts of 4 MiB and data in parts of 2 MiB, each in its own file.
- **A function with some hundred nested allocations overflows the stack of the compiler** in `blood build`, with a backtrace
  but no name. Ours set lists of 265 structs, each with two pointers to new values. In three functions it works.
- **A profile (`--pgo use`) fits only a program that was built in the same folder.** The names of functions that need a
  service end in hashes that depend on what the folder's `.blood` has seen before. With a profile from another copy of the
  same code, LLVM finds almost no function and the build is 5 % faster instead of 25 %. The only sign is `45970 live fn(s)
  unprofiled` instead of about 17,000. Small programs don't show it. `tools/pgo.sh` builds both programs in one folder.
- **On Windows the compiler is slow because of the system's heap.** With the segment heap, the build of the unit tests takes
  70 s instead of 119 s, and that of the compiler tests 63 s instead of 69 s. As administrator, once:
  `reg add "HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\blood.exe" /v
  FrontEndHeapDebugOptions /t REG_DWORD /d 8`. CI does that in `tools/ci/install-blood.sh`.
