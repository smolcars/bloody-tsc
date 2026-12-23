// Package unix has what internal/fswatch calls to watch files on Linux and macOS. The numbers are those
// of the system that has the function; errors have Linux's numbers everywhere.
package unix

import (
	"syscall"
	"unsafe"
)

const (
	EINTR       = syscall.EINTR
	EAGAIN      = syscall.EAGAIN
	EWOULDBLOCK = syscall.EAGAIN

	O_RDONLY   = 0
	O_NONBLOCK = 0x800
	O_CLOEXEC  = 0x80000

	S_IFMT  = 0xf000
	S_IFDIR = 0x4000
)

//blood:rt.native.file_close
func fileClose(fd int) int

//blood:rt.native.file_read
func fileRead(fd int, b []byte, wait bool) int

//blood:rt.native.write_some
func writeSome(fd int, b []byte) int

//blood:rt.native.make_pipe
func makePipe(ends *[2]int64) int

//blood:rt.native.file_stat
func fileStat(path string, follow bool, out *[8]int64) int

//blood:rt.native.fd_stat
func fdStat(fd int, out *[8]int64) int

func check(r int) (int, error) {
	if r < 0 {
		return -1, syscall.Errno(-r)
	}
	return r, nil
}

func failed(r int) error {
	_, err := check(r)
	return err
}

func Close(fd int) error                        { return failed(fileClose(fd)) }
func Read(fd int, p []byte) (n int, err error)  { return check(fileRead(fd, p, false)) }
func Write(fd int, p []byte) (n int, err error) { return check(writeSome(fd, p)) }

func Pipe(p []int) error {
	var ends [2]int64
	err := failed(makePipe(&ends))
	p[0], p[1] = int(ends[0]), int(ends[1])
	return err
}

func Pipe2(p []int, flags int) error { return Pipe(p) }

type Stat_t struct {
	Mode     uint32
	Dev, Ino uint64
}

func (s *Stat_t) set(r int, out *[8]int64) error {
	s.Mode, s.Dev, s.Ino = uint32(out[0]), uint64(out[4]), uint64(out[5])
	return failed(r)
}

func Stat(path string, stat *Stat_t) error {
	var out [8]int64
	return stat.set(fileStat(path, true, &out), &out)
}

func Lstat(path string, stat *Stat_t) error {
	var out [8]int64
	return stat.set(fileStat(path, false, &out), &out)
}

func Fstat(fd int, stat *Stat_t) error {
	var out [8]int64
	return stat.set(fdStat(fd, &out), &out)
}

// Linux

const (
	POLLIN = 1

	IN_MODIFY      = 0x2
	IN_MOVED_FROM  = 0x40
	IN_MOVED_TO    = 0x80
	IN_CREATE      = 0x100
	IN_DELETE      = 0x200
	IN_DELETE_SELF = 0x400
	IN_MOVE_SELF   = 0x800
	IN_Q_OVERFLOW  = 0x4000
	IN_ONLYDIR     = 0x1000000
	IN_DONT_FOLLOW = 0x2000000
	IN_EXCL_UNLINK = 0x4000000
	IN_ISDIR       = 0x40000000

	IN_NONBLOCK = O_NONBLOCK
	IN_CLOEXEC  = O_CLOEXEC

	SizeofInotifyEvent = 16
)

type PollFd struct {
	Fd      int32
	Events  int16
	Revents int16
}

type InotifyEvent struct {
	Wd     int32
	Mask   uint32
	Cookie uint32
	Len    uint32
}

//blood:rt.native.poll_files
func pollFiles(fds unsafe.Pointer, n, timeout int) int

//blood:rt.native.inotify_new
func inotifyNew() int

//blood:rt.native.inotify_add
func inotifyAdd(fd int, path string, mask uint32) int

//blood:rt.native.inotify_remove
func inotifyRemove(fd int, wd uint32) int

func Poll(fds []PollFd, timeout int) (n int, err error) {
	return check(pollFiles(unsafe.Pointer(&fds[0]), len(fds), timeout))
}

func InotifyInit1(flags int) (fd int, err error) { return check(inotifyNew()) }

func InotifyAddWatch(fd int, path string, mask uint32) (wd int, err error) {
	return check(inotifyAdd(fd, path, mask))
}

func InotifyRmWatch(fd int, wd uint32) (success int, err error) { return check(inotifyRemove(fd, wd)) }

// macOS

const (
	EVFILT_READ  = -1
	EVFILT_VNODE = -4

	EV_ADD    = 0x1
	EV_ENABLE = 0x4
	EV_CLEAR  = 0x20
	EV_ERROR  = 0x4000

	NOTE_DELETE = 0x1
	NOTE_WRITE  = 0x2
	NOTE_EXTEND = 0x4
	NOTE_ATTRIB = 0x8
	NOTE_RENAME = 0x20
	NOTE_REVOKE = 0x40
)

type Kevent_t struct {
	Ident  uint64
	Filter int16
	Flags  uint16
	Fflags uint32
	Data   int64
	Udata  uint64
}

//blood:rt.native.kqueue_new
func kqueueNew() int

//blood:rt.native.kevent
func keventCall(kq int, changes unsafe.Pointer, nchanges int, events unsafe.Pointer, nevents int) int

//blood:rt.native.open_to_watch
func openToWatch(path string) int

func Kqueue() (fd int, err error) { return check(kqueueNew()) }

func SetKevent(k *Kevent_t, fd, mode, flags int) {
	k.Ident, k.Filter, k.Flags = uint64(fd), int16(mode), uint16(flags)
}

// Kevent has no time limit.
func Kevent(kq int, changes, events []Kevent_t, timeout *struct{}) (n int, err error) {
	var c, e unsafe.Pointer
	if len(changes) > 0 {
		c = unsafe.Pointer(&changes[0])
	}
	if len(events) > 0 {
		e = unsafe.Pointer(&events[0])
	}
	return check(keventCall(kq, c, len(changes), e, len(events)))
}

// Open is only for files to watch.
func Open(path string, mode int, perm uint32) (fd int, err error) { return check(openToWatch(path)) }
