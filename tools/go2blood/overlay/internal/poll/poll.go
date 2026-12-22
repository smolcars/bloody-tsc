// Package poll has only the errors that package os names. rt/os.blood reads and writes.
package poll

import "errors"

var (
	ErrFileClosing      = errors.New("use of closed file")
	ErrNoDeadline       = errors.New("file type does not support deadline")
	ErrNotPollable      = errors.New("not pollable")
	ErrDeadlineExceeded = error(&DeadlineExceededError{})
)

type DeadlineExceededError struct{}

func (e *DeadlineExceededError) Error() string   { return "i/o timeout" }
func (e *DeadlineExceededError) Timeout() bool   { return true }
func (e *DeadlineExceededError) Temporary() bool { return true }
