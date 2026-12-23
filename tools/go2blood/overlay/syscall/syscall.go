// Package syscall has what the packages os, os/exec, os/signal and time need, and what TypeScript
// uses itself: errors, signals, the environment, and a few calls. rt/os.blood does the work.
//
// The numbers of errors, signals and flags are Linux's on every system. Errors of Windows and macOS
// that have no such number are otherErrors plus the system's own.
package syscall

import (
	errorspkg "errors"
	"internal/oserror"
	"runtime"
	"strconv"
	"sync"
)

const windows = 2

//blood:rt.native.system
func system() int

const (
	Stdin  = 0
	Stdout = 1
	Stderr = 2
)

const (
	O_RDONLY    = 0
	O_WRONLY    = 1
	O_RDWR      = 2
	O_ACCMODE   = 3
	O_CREAT     = 0x40
	O_EXCL      = 0x80
	O_TRUNC     = 0x200
	O_APPEND    = 0x400
	O_SYNC      = 0x101000
	O_DIRECTORY = 0x10000
	O_CLOEXEC   = 0x80000
)

const (
	S_IFMT   = 0xf000
	S_IFSOCK = 0xc000
	S_IFLNK  = 0xa000
	S_IFREG  = 0x8000
	S_IFBLK  = 0x6000
	S_IFDIR  = 0x4000
	S_IFCHR  = 0x2000
	S_IFIFO  = 0x1000
	S_ISUID  = 0x800
	S_ISGID  = 0x400
	S_ISVTX  = 0x200
)

const otherErrors = 0x10000

type Errno uintptr

//blood:rt.native.win_message
func winMessage(code int) string

func (e Errno) Error() string {
	if system() == windows {
		code := 0
		switch {
		case e == ENOENT:
			code = 2
		case e == ENOTDIR:
			code = 3
		case e >= otherErrors:
			code = int(e) - otherErrors
		}
		if code != 0 {
			if s := winMessage(code); s != "" {
				return s
			}
			return "winapi error #" + strconv.Itoa(code)
		}
	} else if runtime.GOOS == "darwin" {
		if s, ok := macMessages[e]; ok {
			return s
		}
	}
	if int(e) < len(messages) && messages[e] != "" {
		return messages[e]
	}
	return "errno " + strconv.Itoa(int(e))
}

// Is maps the errors to those of package io/fs. On Windows, 5 is ERROR_ACCESS_DENIED, 53 BAD_NETPATH,
// 80 FILE_EXISTS, 145 DIR_NOT_EMPTY, 183 ALREADY_EXISTS, 50 NOT_SUPPORTED and 120 CALL_NOT_IMPLEMENTED.
func (e Errno) Is(target error) bool {
	win := Errno(0)
	if system() == windows {
		if e >= otherErrors {
			win = e - otherErrors
		} else if e == ENOTDIR {
			return target == oserror.ErrNotExist
		}
	}
	switch target {
	case oserror.ErrPermission:
		return e == EACCES || e == EPERM || win == 5
	case oserror.ErrExist:
		return e == EEXIST || e == ENOTEMPTY || win == 183 || win == 145 || win == 80
	case oserror.ErrNotExist:
		return e == ENOENT || win == 53
	case errorspkg.ErrUnsupported:
		return e == ENOSYS || e == ENOTSUP || e == EOPNOTSUPP || win == 50 || win == 120
	}
	return false
}

func (e Errno) Temporary() bool {
	return e == EINTR || e == EMFILE || e == ENFILE || e.Timeout()
}

func (e Errno) Timeout() bool {
	return e == EAGAIN || e == EWOULDBLOCK || e == ETIMEDOUT
}

// check turns the result of a function of the runtime into Go's results.
func check(r int) (int, error) {
	if r < 0 {
		return -1, Errno(-r)
	}
	return r, nil
}

// A Signal is a number describing a process signal.
type Signal int

func (s Signal) Signal() {}

func (s Signal) String() string {
	if 0 <= s && int(s) < len(signals) && signals[s] != "" {
		return signals[s]
	}
	return "signal " + strconv.Itoa(int(s))
}

// WaitStatus is what wait says about a process: Linux's form.
type WaitStatus uint32

func (w WaitStatus) Exited() bool    { return w&0x7f == 0 }
func (w WaitStatus) Signaled() bool  { return w&0x7f != 0x7f && w&0x7f != 0 }
func (w WaitStatus) Stopped() bool   { return w&0xff == 0x7f }
func (w WaitStatus) Continued() bool { return w == 0xffff }
func (w WaitStatus) CoreDump() bool  { return w.Signaled() && w&0x80 != 0 }

func (w WaitStatus) ExitStatus() int {
	if !w.Exited() {
		return -1
	}
	return int(w>>8) & 0xff
}

func (w WaitStatus) Signal() Signal {
	if !w.Signaled() {
		return -1
	}
	return Signal(w & 0x7f)
}

// SysProcAttr is there for os/exec. Nothing can be set.
type SysProcAttr struct{}

//blood:rt.native.file_open
func fileOpen(path string, flags int, mode uint32) int

//blood:rt.native.file_close
func fileClose(fd int) int

//blood:rt.native.plain_read
func plainRead(fd int, b []byte) int

//blood:rt.native.plain_write
func plainWrite(fd int, b []byte) int

//blood:rt.native.file_seek
func fileSeek(fd int, offset int64, whence int) int

//blood:rt.native.process_id
func Getpid() int

//blood:rt.native.process_signal
func processSignal(pid, sig int) int

//blood:rt.native.current_dir
func currentDir(err *int) string

//blood:rt.native.exit
func Exit(code int)

//blood:rt.native.make_dir
func makeDir(path string, mode uint32) int

//blood:rt.native.change_dir
func changeDir(path string) int

func Mkdir(path string, mode uint32) error {
	_, err := check(makeDir(path, mode))
	return err
}

func Chdir(path string) error {
	_, err := check(changeDir(path))
	return err
}

func Getpagesize() int { return 4096 }

// A RawConn is only a name here: os.File has none.
type RawConn interface {
	Control(f func(fd uintptr)) error
	Read(f func(fd uintptr) (done bool)) error
	Write(f func(fd uintptr) (done bool)) error
}

func Open(path string, mode int, perm uint32) (fd int, err error) {
	return check(fileOpen(path, mode, perm))
}

func Read(fd int, p []byte) (n int, err error) { return check(plainRead(fd, p)) }

func Write(fd int, p []byte) (n int, err error) { return check(plainWrite(fd, p)) }

func Seek(fd int, offset int64, whence int) (off int64, err error) {
	n, err := check(fileSeek(fd, offset, whence))
	return int64(n), err
}

func Close(fd int) error {
	_, err := check(fileClose(fd))
	return err
}

// Umask sets which permissions new files do not get, and returns what it was.
//
//blood:rt.native.umask
func Umask(mask int) (oldmask int)

//blood:rt.native.exec
func exec(path string, args, env []string) int

// Exec turns this process into another program. Windows has no such thing.
func Exec(path string, args []string, env []string) error {
	_, err := check(exec(path, args, env))
	return err
}

func Kill(pid int, sig Signal) error {
	_, err := check(processSignal(pid, int(sig)))
	return err
}

func Getwd() (string, error) {
	r := 0
	dir := currentDir(&r)
	_, err := check(r)
	return dir, err
}

// The environment: "key=value", without the entries that were removed.
var (
	envLock sync.RWMutex
	envs    = environment()
)

//blood:rt.native.environment
func environment() []string

// find returns the first entry for the key, and where its value starts. As on Windows, the case does
// not matter there, and names can start with "=".
func find(key string) (at, value int) {
	for i, s := range envs {
		if len(s) > len(key) && s[len(key)] == '=' && (s[:len(key)] == key || system() == windows && equalFold(s[:len(key)], key)) {
			return i, len(key) + 1
		}
	}
	return -1, 0
}

func equalFold(a, b string) bool {
	upper := func(c byte) byte {
		if 'a' <= c && c <= 'z' {
			c -= 'a' - 'A'
		}
		return c
	}
	for i := range len(a) {
		if upper(a[i]) != upper(b[i]) {
			return false
		}
	}
	return true
}

func Getenv(key string) (value string, found bool) {
	if len(key) == 0 {
		return "", false
	}
	envLock.RLock()
	defer envLock.RUnlock()
	i, v := find(key)
	if i < 0 {
		return "", false
	}
	return envs[i][v:], true
}

func Setenv(key, value string) error {
	if len(key) == 0 {
		return EINVAL
	}
	for i := range len(key) {
		if (key[i] == '=' && (i > 0 || system() != windows)) || key[i] == 0 {
			return EINVAL
		}
	}
	for i := range len(value) {
		if value[i] == 0 {
			return EINVAL
		}
	}
	envLock.Lock()
	defer envLock.Unlock()
	if i, _ := find(key); i >= 0 {
		envs[i] = key + "=" + value
	} else {
		envs = append(envs, key+"="+value)
	}
	return nil
}

func Unsetenv(key string) error {
	envLock.Lock()
	defer envLock.Unlock()
	for len(key) > 0 {
		i, _ := find(key)
		if i < 0 {
			break
		}
		envs = append(envs[:i], envs[i+1:]...)
	}
	return nil
}

func Clearenv() {
	envLock.Lock()
	defer envLock.Unlock()
	envs = nil
}

func Environ() []string {
	envLock.RLock()
	defer envLock.RUnlock()
	return append(make([]string, 0, len(envs)), envs...)
}
