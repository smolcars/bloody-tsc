// Package term has the two functions that TypeScript calls.
package term

import "syscall"

//blood:rt.native.is_terminal
func IsTerminal(fd int) bool

//blood:rt.native.terminal_size
func terminalSize(fd int) (width, height, err int)

func GetSize(fd int) (width, height int, err error) {
	width, height, e := terminalSize(fd)
	if e < 0 {
		return 0, 0, syscall.Errno(-e)
	}
	return width, height, nil
}
