# Overlay

Go packages that replace others when the translator loads the program, by import path. Go's own library
is translated like the compiler itself. Only what is not plain Go needs a replacement: the runtime,
assembly, system calls, reflection.

- A folder replaces the whole package. With a file named `PARTIAL` in it, only the files of the same
  name are replaced, and other files are added. With a file named `KEEP`, only the original files that
  it lists are used, next to those here. They can also be files for other systems, such as `kqueue.go`: one
  translated program is for all systems.
- Write plain, simple Go. Leave out what the compiler never calls.
- A function without a body is written in Blood. Its comment names the Blood function, which usually
  lives in [`rt/native.blood`](../../../rt/native.blood):

  ```go
  //blood:rt.native.index_byte
  func IndexByte(b []byte, c byte) int
  ```

- With a body, that comment is for the translated program, and the body for real Go. So a test can compare both.
- To replace one function of a package that is otherwise fine, add it to [`skip.txt`](../skip.txt). This also works for
  functions that Go itself writes in assembly, or whose bodies don't type-check with the packages here.
- To do something before or after one function of a `PARTIAL` package, write a function of the same name with the comment
  `//overlay:was otherName`. The original gets that other name, so the new one can call it.
- `EXTRA_OVERLAY=folder:folder` adds more overlays, for trying something out.
- [`no-servers`](../no-servers) is an overlay of its own. It takes the two servers out of `tsc`, but not out of its tests.
- Everything lives in one heap and nothing is freed. A pointer is a handle of 4 bytes that can only
  point to multiples of 8. [`docs/DESIGN.md`](../../../docs/DESIGN.md) has the layout of all types.
