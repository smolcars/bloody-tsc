package net

import (
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Sockets with a path as their address: "unix" is the only network there is. On Windows they are named pipes,
// which Go has only in other packages: the path is then \\.\pipe\name.

type UnixAddr struct {
	Name string
	Net  string
}

func (a *UnixAddr) Network() string { return a.Net }

func (a *UnixAddr) String() string {
	if a == nil {
		return "<nil>"
	}
	return a.Name
}

//blood:rt.native.socket_listen
func socketListen(path string) int

//blood:rt.native.socket_dial
func socketDial(path string) int

//blood:rt.native.socket_again
func socketAgain(path string) int

//blood:rt.native.socket_accept
func socketAccept(fd int) int

func Listen(network, address string) (Listener, error) {
	at := &UnixAddr{address, network}
	if network != "unix" {
		return nil, &OpError{Op: "listen", Net: network, Err: errOnlyUnix}
	}
	fd := socketListen(address)
	if fd < 0 {
		return nil, &OpError{Op: "listen", Net: network, Addr: at, Err: os.NewSyscallError("bind", syscall.Errno(-fd))}
	}
	return &unixListener{fd: fd, at: at}, nil
}

func Dial(network, address string) (Conn, error) { return DialTimeout(network, address, 0) }

// DialTimeout never needs its timeout: somebody listens at a path or not.
func DialTimeout(network, address string, timeout time.Duration) (Conn, error) {
	at := &UnixAddr{address, network}
	if network != "unix" {
		return nil, &OpError{Op: "dial", Net: network, Err: errOnlyUnix}
	}
	fd := socketDial(address)
	if fd < 0 {
		return nil, &OpError{Op: "dial", Net: network, Addr: at, Err: os.NewSyscallError("connect", syscall.Errno(-fd))}
	}
	return &unixConn{file: os.NewFile(uintptr(fd), address), local: &UnixAddr{"", network}, remote: at}, nil
}

type unixListener struct {
	closed atomic.Bool
	lock   sync.Mutex // whoever uses fd has it
	fd     int        // below 0 is an error
	at     *UnixAddr
}

func (l *unixListener) Addr() Addr { return l.at }

func (l *unixListener) fail(op string, err error) error {
	return &OpError{Op: op, Net: l.at.Net, Addr: l.at, Err: err}
}

func (l *unixListener) Accept() (Conn, error) {
	for !l.closed.Load() {
		// Waits for 100 ms at most, so that Close gets its turn.
		l.lock.Lock()
		fd := -int(syscall.EAGAIN)
		if !l.closed.Load() {
			if fd = l.fd; fd >= 0 {
				fd = socketAccept(l.fd)
			}
			if fd == l.fd && fd >= 0 { // A named pipe is for one connection.
				l.fd = socketAgain(l.at.Name)
			}
		}
		l.lock.Unlock()
		if fd >= 0 {
			return &unixConn{file: os.NewFile(uintptr(fd), l.at.Name), local: l.at, remote: &UnixAddr{"", l.at.Net}}, nil
		}
		if err := syscall.Errno(-fd); err != syscall.EAGAIN && err != syscall.EINTR {
			return nil, l.fail("accept", os.NewSyscallError("accept", err))
		}
	}
	return nil, l.fail("accept", ErrClosed)
}

// Close also removes the socket's file, as in Go.
func (l *unixListener) Close() error {
	if l.closed.Swap(true) {
		return l.fail("close", ErrClosed)
	}
	l.lock.Lock()
	defer l.lock.Unlock()
	if l.fd < 0 {
		return nil
	}
	if runtime.GOOS != "windows" {
		os.Remove(l.at.Name)
	}
	if err := syscall.Close(l.fd); err != nil {
		return l.fail("close", err)
	}
	return nil
}

type unixConn struct {
	file          *os.File
	local, remote *UnixAddr
}

func (c *unixConn) LocalAddr() Addr  { return c.local }
func (c *unixConn) RemoteAddr() Addr { return c.remote }

func (c *unixConn) Read(b []byte) (int, error) {
	n, err := c.file.Read(b)
	return n, c.wrap("read", err)
}

func (c *unixConn) Write(b []byte) (int, error) {
	n, err := c.file.Write(b)
	return n, c.wrap("write", err)
}

func (c *unixConn) Close() error { return c.wrap("close", c.file.Close()) }

// wrap turns the error of a file into that of a connection.
func (c *unixConn) wrap(op string, err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	var path *os.PathError
	if errors.As(err, &path) {
		err = path.Err
	}
	if errors.Is(err, os.ErrClosed) {
		err = ErrClosed
	}
	return &OpError{Op: op, Net: c.remote.Net, Source: c.local, Addr: c.remote, Err: err}
}

func (c *unixConn) SetDeadline(t time.Time) error      { return c.file.SetDeadline(t) }
func (c *unixConn) SetReadDeadline(t time.Time) error  { return c.file.SetReadDeadline(t) }
func (c *unixConn) SetWriteDeadline(t time.Time) error { return c.file.SetWriteDeadline(t) }
