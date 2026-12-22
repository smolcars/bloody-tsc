# Overlay

Go packages that replace others when the translator loads the program, by import path. Go's own library
is translated like the compiler itself. Only what is not plain Go needs a replacement: the runtime,
assembly, system calls, reflection.

- A folder replaces the whole package. With a file named `PARTIAL` in it, only the files of the same
  name are replaced, and other files are added.
- Write plain, simple Go. Leave out what the compiler never calls.
- A function without a body is written in Blood. Its comment names the Blood function, which usually
  lives in [`rt/native.blood`](../../../rt/native.blood):

  ```go
  //blood:rt.native.index_byte
  func IndexByte(b []byte, c byte) int
  ```

- To replace one function of a package that is otherwise fine, add it to [`skip.txt`](../skip.txt).
- Everything lives in one heap and nothing is freed. A pointer is a handle of 4 bytes that can only
  point to multiples of 8. [`docs/DESIGN.md`](../../../docs/DESIGN.md) has the layout of all types.
