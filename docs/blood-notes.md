# Blood notes

Things in Blood 0.0.19 that surprised us, and what we do about each.

- **A package that uses `rt` needs `Dep { name: "rt", allow_ffi: true }`.** Without it the checker refuses every function
  of `rt` and says that `rt` declares no `ffi`, which is not the cause.
- **A package folder may not be a symbolic link.** The checker says so and stops.
- **`Ptr.read` and `MutPtr.write` test for null**, and LLVM drops the test only if it can prove that the address is not 0.
  It can for `BASE + handle * 8` with a `u32` handle. It cannot for `BASE +` an unknown `u64`. So `Slice.start` masks the
  offset with 36 ones, which is one cheap instruction: a loop that only adds up a slice ran 37% faster, other code the same.
  A refined type or a `requires` tells LLVM nothing.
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
