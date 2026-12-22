package nativepath

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

//blood:rt.native.real_path
func realPath(path string, err *int) string

// Realpath asks the system, but not on macOS, whose answer can be another link to the same file.
func Realpath(path string) (string, error) {
	if runtime.GOOS == "darwin" {
		return filepath.EvalSymlinks(path)
	}
	e := 0
	real := realPath(path, &e)
	if e >= 0 {
		return real, nil
	}
	if syscall.Errno(-e) == syscall.ENOENT && runtime.GOOS == "linux" {
		// The file is missing, or /proc is.
		if _, err := os.Stat(path); err == nil {
			return filepath.EvalSymlinks(path)
		}
	}
	return "", &os.PathError{Op: "open", Path: path, Err: syscall.Errno(-e)}
}
