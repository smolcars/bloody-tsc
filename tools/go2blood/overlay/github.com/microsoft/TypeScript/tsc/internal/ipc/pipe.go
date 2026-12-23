package ipc

import (
	"errors"
	"net"
	"os"
	"runtime"
	"syscall"
)

// On Windows, clients connect to a named pipe. The other systems have a socket in a directory that only the user can read.

var windows = runtime.GOOS == "windows"

//overlay:was newSocketListener
func newPipeListener(path string) (net.Listener, func() error, error) {
	if !windows {
		return newSocketListener(path)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		var number syscall.Errno
		errors.As(err, &number)
		return nil, nil, &os.PathError{Op: "open", Path: path, Err: number}
	}
	return listener, nil, nil
}

//overlay:was newPrivateSocketListener
func newPrivatePipeListener(name string) (net.Listener, func() error, error) {
	if !windows {
		return newPrivateSocketListener(name)
	}
	return newPipeListener(GeneratePipePath(name))
}

//overlay:was generateSocketPath
func GeneratePipePath(name string) string {
	if !windows {
		return generateSocketPath(name)
	}
	return `\\.\pipe\` + name
}
