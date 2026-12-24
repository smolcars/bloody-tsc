package os

import (
	"errors"
	"internal/filepathlite"
	"internal/poll"
	"internal/testlog"
	"io"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// What Go's own files of this package need from the system. The functions are in rt/os.blood. A result
// below 0, or *err below 0, is an error.

//blood:rt.native.file_open
func fileOpen(path string, flags int, mode uint32) int

//blood:rt.native.file_close
func fileClose(fd int) int

//blood:rt.native.file_cancel
func fileCancel(fd int) bool

//blood:rt.native.file_read
func fileRead(fd int, b []byte, wait bool) int

//blood:rt.native.write_some
func writeSome(fd int, b []byte) int

//blood:rt.native.pipe_write
func pipeWrite(fd int, b []byte) int

//blood:rt.native.file_seek
func fileSeek(fd int, offset int64, whence int) int

//blood:rt.native.file_list
func fileList(path string, kinds *[]uint64, err *int) []string

//blood:rt.native.fd_list
func fdList(fd int, kinds *[]uint64, err *int) []string

//blood:rt.native.print
func printTo(fd int, b []byte)

//blood:rt.native.remove
func removeFile(path string) int

//blood:rt.native.rename
func renameFile(from, to string) int

//blood:rt.native.make_link
func makeLink(target, path string, isDir bool) int

//blood:rt.native.read_link
func readLink(path string, err *int) string

//blood:rt.native.set_mode
func setMode(path string, mode uint32) int

//blood:rt.native.set_times
func setTimes(path string, access, change int64) int

//blood:rt.native.make_pipe
func makePipe(ends *[2]int64) int

//blood:rt.native.executable
func executable(err *int) string

//blood:rt.native.win_console_setup
func consoleSetup()

//blood:rt.native.arguments
func arguments() []string

var windows = runtime.GOOS == "windows"

var Args = arguments()

func init() {
	if windows {
		consoleSetup()
	}
}

// failed makes an error of a result, or nil.
func failed(r int) error {
	if r < 0 {
		return syscall.Errno(-r)
	}
	return nil
}

func pathError(op, path string, r int) error {
	if r < 0 {
		return &PathError{Op: op, Path: path, Err: syscall.Errno(-r)}
	}
	return nil
}

// These are constants in Go, but here one program is for all systems.
var (
	PathSeparator     = filepathlite.Separator
	PathListSeparator = filepathlite.ListSeparator
	DevNull           = map[bool]string{false: "/dev/null", true: "NUL"}[windows]
)

func IsPathSeparator(c uint8) bool { return filepathlite.IsPathSeparator(c) }

type file struct {
	sysfd      atomic.Int64 // closed, or noFile
	users      atomic.Int32 // how many read or write now
	unclosed   atomic.Int64 // what the last of them has to close, plus 1
	name       string
	dirinfo    atomic.Pointer[dirInfo]
	listing    sync.Mutex // for readdir
	writing    sync.Mutex // one write to a pipe at a time, so that their bytes don't mix
	appendMode bool
	waits      bool // reading and writing can take long, as with a pipe
	direct     bool // see Direct
}

const (
	closed = -1
	noFile = -2 // for ReadDir, which has read all names already
)

func newFile(fd int, name string, waits bool) *File {
	f := &File{&file{name: name, waits: waits}}
	f.sysfd.Store(int64(fd))
	return f
}

func newFileFromNewFile(fd uintptr, name string) *File {
	if int(fd) < 0 {
		return nil
	}
	return newFile(int(fd), name, true)
}

func openFileNolog(name string, flag int, perm FileMode) (*File, error) {
	if name == "" && windows {
		return nil, &PathError{Op: "open", Path: name, Err: syscall.ENOENT}
	}
	fd := fileOpen(name, flag, syscallMode(perm))
	if fd < 0 {
		return nil, pathError("open", name, fd)
	}
	return newFile(fd, name, false), nil
}

func (f *File) checkValid(op string) error {
	if f == nil {
		return ErrInvalid
	}
	return nil
}

func (f *File) fd() uintptr {
	if f == nil {
		return ^uintptr(0)
	}
	return uintptr(f.sysfd.Load())
}

// begin returns the descriptor for a read or write, which must call end.
func (f *File) begin() (int, error) {
	f.users.Add(1)
	fd := int(f.sysfd.Load())
	if fd < 0 {
		f.end()
		return 0, poll.ErrFileClosing
	}
	return fd, nil
}

func (f *File) end() {
	if f.users.Add(-1) == 0 {
		f.closeNow()
	}
}

func (f *File) closeNow() int {
	if fd := f.unclosed.Swap(0) - 1; fd >= 0 {
		return fileClose(int(fd))
	}
	return 0
}

func (f *File) read(b []byte) (int, error) {
	fd, err := f.begin()
	if err != nil {
		return 0, err
	}
	defer f.end()
	if len(b) == 0 {
		return 0, nil
	}
	n := fileRead(fd, b, f.waits)
	for n == -int(syscall.EAGAIN) && f.waits {
		if f.sysfd.Load() < 0 {
			return 0, poll.ErrFileClosing
		}
		n = fileRead(fd, b, true)
	}
	if n == 0 {
		return 0, io.EOF
	}
	return max(n, 0), failed(n)
}

// Direct turns off the buffer of standard output, for a program that talks to another one. What is in the buffer is
// written by the goroutine that waits next. If that is the one that reads, and the other program doesn't read what we
// write, nobody reads anymore.
func (f *File) Direct() { f.direct = true }

func (f *File) writeDirect(fd int, b []byte) (n int, err error) {
	f.writing.Lock()
	defer f.writing.Unlock()
	for n < len(b) {
		wrote, err := syscall.Write(fd, b[n:])
		if err == syscall.EPIPE {
			printTo(fd, b[n:]) // Ends the program, as in Go.
		}
		if err != nil {
			return n, err
		}
		n += wrote
	}
	return n, nil
}

// Standard output and error have buffers, which the runtime writes out before it waits or ends. So
// errors of these writes are lost, but for that of a closed pipe, which ends the program as in Go.
func (f *File) write(b []byte) (n int, err error) {
	fd, err := f.begin()
	if err != nil {
		return 0, err
	}
	defer f.end()
	if f.direct {
		return f.writeDirect(fd, b)
	}
	if fd == syscall.Stdout || fd == syscall.Stderr {
		printTo(fd, b)
		return len(b), nil
	}
	if f.waits {
		return f.writePipe(fd, b)
	}
	for n < len(b) {
		wrote := writeSome(fd, b[n:])
		if wrote <= 0 {
			return n, writeError(wrote)
		}
		n += wrote
	}
	return n, nil
}

// writeError is for a write that took nothing: 0, or an error of the runtime.
func writeError(n int) error {
	if n == 0 {
		return io.ErrUnexpectedEOF
	}
	return failed(n)
}

func (f *File) writePipe(fd int, b []byte) (n int, err error) {
	f.writing.Lock()
	defer f.writing.Unlock()
	for n < len(b) {
		if f.sysfd.Load() < 0 {
			return n, poll.ErrFileClosing
		}
		wrote := pipeWrite(fd, b[n:])
		if wrote <= 0 && wrote != -int(syscall.EAGAIN) {
			return n, writeError(wrote)
		}
		n += max(wrote, 0)
	}
	return n, nil
}

func (f *File) seek(offset int64, whence int) (int64, error) {
	fd, err := f.begin()
	if err != nil {
		return 0, err
	}
	defer f.end()
	if f.dirinfo.Swap(nil) != nil && windows { // A directory: the next readdir starts again.
		return 0, nil
	}
	n := fileSeek(fd, offset, whence)
	return int64(n), failed(n)
}

// Reading and writing at an offset moves the position, unlike in Go.
func (f *File) pread(b []byte, off int64) (int, error) {
	if _, err := f.seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return f.read(b)
}

func (f *File) pwrite(b []byte, off int64) (int, error) {
	if _, err := f.seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	return f.write(b)
}

func (f *File) readFrom(r io.Reader) (int64, bool, error) { return 0, false, nil }
func (f *File) writeTo(w io.Writer) (int64, bool, error)  { return 0, false, nil }
func epipecheck(f *File, err error)                       {}

func (f *File) Close() error {
	if f == nil {
		return ErrInvalid
	}
	fd := f.sysfd.Swap(closed)
	if fd == closed {
		return &PathError{Op: "close", Path: f.name, Err: ErrClosed}
	}
	if fd == noFile {
		return nil
	}
	f.users.Add(1) // The descriptor stays open meanwhile.
	for f.users.Load() > 1 && fileCancel(int(fd)) {
		time.Sleep(time.Millisecond)
	}
	f.unclosed.Store(fd + 1)
	if f.users.Add(-1) > 0 {
		return nil // The last user closes it.
	}
	return pathError("close", f.name, f.closeNow())
}

// Sync does nothing: no caller here needs the file to survive a power failure.
func (f *File) Sync() error { return f.checkValid("sync") }

func (f *File) setDeadline(time.Time) error       { return poll.ErrNoDeadline }
func (f *File) setReadDeadline(time.Time) error   { return poll.ErrNoDeadline }
func (f *File) setWriteDeadline(time.Time) error  { return poll.ErrNoDeadline }
func newRawConn(f *File) (syscall.RawConn, error) { return nil, errors.ErrUnsupported }
func fixLongPath(name string) string              { return name }
func ignoringEINTR(fn func() error) error         { return fn() }
func Hostname() (name string, err error)          { return "", errors.ErrUnsupported }

const supportsCreateWithStickyBit = true

//blood:rt.native.user_id
func userID(effective bool) int

func Getuid() int  { return userID(false) }
func Geteuid() int { return userID(true) }

//blood:rt.native.file_truncate
func fileTruncate(fd int, size int64) int

func (f *File) Truncate(size int64) error {
	if err := f.checkValid("truncate"); err != nil {
		return err
	}
	fd, err := f.begin()
	if err != nil {
		return f.wrapErr("truncate", err)
	}
	defer f.end()
	return pathError("truncate", f.name, fileTruncate(fd, size))
}

func Truncate(name string, size int64) error {
	fd := fileOpen(name, O_WRONLY, 0)
	if fd < 0 {
		return pathError("truncate", name, fd)
	}
	defer fileClose(fd)
	return pathError("truncate", name, fileTruncate(fd, size))
}

func Pipe() (r *File, w *File, err error) {
	var ends [2]int64
	if e := makePipe(&ends); e < 0 {
		return nil, nil, NewSyscallError("pipe2", failed(e))
	}
	return newFile(int(ends[0]), "|0", true), newFile(int(ends[1]), "|1", true), nil
}

func syscallMode(i FileMode) (o uint32) {
	o |= uint32(i.Perm())
	if i&ModeSetuid != 0 {
		o |= syscall.S_ISUID
	}
	if i&ModeSetgid != 0 {
		o |= syscall.S_ISGID
	}
	if i&ModeSticky != 0 {
		o |= syscall.S_ISVTX
	}
	return
}

func Remove(name string) error { return pathError("remove", name, removeFile(name)) }

func rename(oldname, newname string) error {
	// A directory is not replaced.
	if fi, err := Lstat(newname); err == nil && fi.IsDir() && !windows {
		if ofi, err := Lstat(oldname); err != nil {
			if pe, ok := err.(*PathError); ok {
				err = pe.Err
			}
			return &LinkError{"rename", oldname, newname, err}
		} else if newname == oldname || !SameFile(fi, ofi) {
			return &LinkError{"rename", oldname, newname, syscall.EEXIST}
		}
	}
	if e := renameFile(oldname, newname); e < 0 {
		return &LinkError{"rename", oldname, newname, failed(e)}
	}
	return nil
}

func Symlink(oldname, newname string) error {
	isDir := false
	target := oldname
	if windows {
		// The link has to say whether it leads to a directory. The target is relative to the link.
		target = filepathlite.FromSlash(oldname)
		dest := target
		if filepathlite.VolumeName(target) == "" {
			if target != "" && IsPathSeparator(target[0]) {
				dest = filepathlite.VolumeName(newname) + target
			} else {
				dest = filepathlite.Dir(newname) + `\` + target
			}
		}
		fi, err := Stat(dest)
		isDir = err == nil && fi.IsDir()
	}
	if e := makeLink(target, newname, isDir); e < 0 {
		return &LinkError{"symlink", oldname, newname, failed(e)}
	}
	return nil
}

func readlink(name string) (string, error) {
	e := 0
	s := readLink(name, &e)
	return s, pathError("readlink", name, e)
}

func chmod(name string, mode FileMode) error {
	return pathError("chmod", name, setMode(name, syscallMode(mode)))
}

func (f *File) chmod(mode FileMode) error {
	if f == nil {
		return ErrInvalid
	}
	return chmod(f.name, mode)
}

func Chtimes(name string, atime time.Time, mtime time.Time) error {
	// The runtime leaves a time as it is for this number.
	ns := func(t time.Time) int64 {
		if t.IsZero() {
			return math.MinInt64
		}
		return t.UnixNano()
	}
	return pathError("chtimes", name, setTimes(name, ns(atime), ns(mtime)))
}

// Only Chdir uses it here.
var getwdCache struct {
	sync.Mutex
	dir string
}

func Getwd() (dir string, err error) {
	if !windows {
		// The shell's name for the directory, which can lead through links.
		if dir = Getenv("PWD"); len(dir) > 0 && dir[0] == '/' {
			dot, err := statNolog(".")
			if err != nil {
				return "", err
			}
			if d, err := statNolog(dir); err == nil && SameFile(dot, d) {
				return dir, nil
			}
		}
	}
	dir, err = syscall.Getwd()
	return dir, NewSyscallError("getwd", err)
}

func tempDir() string {
	if windows {
		for _, name := range []string{"TMP", "TEMP", "USERPROFILE", "SystemRoot"} {
			if dir := Getenv(name); dir != "" {
				dir = filepathlite.FromSlash(dir)
				if len(dir) > 3 && dir[len(dir)-1] == '\\' {
					dir = dir[:len(dir)-1]
				}
				return dir
			}
		}
	}
	if dir := Getenv("TMPDIR"); dir != "" {
		return dir
	}
	return "/tmp"
}

func Executable() (string, error) {
	e := 0
	path := executable(&e)
	if e < 0 {
		if windows {
			return "", failed(e)
		}
		return "", pathError("readlink", "/proc/self/exe", e)
	}
	if path != "" && !filepathlite.IsAbs(path) {
		// On macOS it can be relative to the directory where the program started.
		dir, err := Getwd()
		if err != nil {
			return path, err
		}
		path = filepathlite.Clean(dir + "/" + path)
	}
	return path, nil
}

func Exit(code int) {
	if code == 0 && testlog.PanicOnExit0() {
		panic("unexpected call to os.Exit(0) during test")
	}
	syscall.Exit(code)
}

func removeAll(path string) error {
	if path == "" {
		return nil
	}
	for len(path) > 1 && IsPathSeparator(path[len(path)-1]) {
		path = path[:len(path)-1]
	}
	if endsWithDot(path) {
		return &PathError{Op: "RemoveAll", Path: path, Err: syscall.EINVAL}
	}
	e := removeFile(path)
	if e >= 0 || IsNotExist(failed(e)) {
		return nil
	}
	info, err := Lstat(path)
	if err != nil {
		if err := err.(*PathError).Err; IsNotExist(err) || err == syscall.ENOTDIR {
			return nil
		}
		return err
	}
	op := "unlinkat"
	if windows {
		op = "remove"
	}
	if !info.IsDir() {
		return pathError(op, path, e)
	}
	var first error
	for range 3 { // others may add files at the same time
		var kinds []uint64
		first = nil
		e = 0
		for _, name := range fileList(path, &kinds, &e) {
			if err := removeAll(path + string(PathSeparator) + name); err != nil && first == nil {
				first = err
			}
		}
		if e < 0 && !IsNotExist(failed(e)) && first == nil {
			first = pathError("open", path, e)
		}
		if e = removeFile(path); e >= 0 || IsNotExist(failed(e)) {
			return nil
		}
		if first != nil {
			return first
		}
		if windows && IsPermission(failed(e)) {
			setMode(path, uint32(info.Mode().Perm()|0200))
		}
	}
	return pathError(op, path, e)
}
