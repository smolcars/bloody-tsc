package fswatch

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"
)

// Go's windows.go reads the changes from addresses that our pointers can't have. This does the same
// with functions of rt/watch.blood, and with one buffer for each directory.

//blood:rt.native.watch_open
func watchOpen(path string, state *[4]uint64) int

//blood:rt.native.watch_start
func watchStart(handle int, recursive bool, state *[4]uint64, buf []byte) int

//blood:rt.native.watch_wait
func watchWait(handle int, state *[4]uint64) int

//blood:rt.native.watch_cancel
func watchCancel(handle int)

//blood:rt.native.watch_close
func watchClose(handle int, state *[4]uint64)

//blood:rt.native.watch_names
func watchNames(buf []byte, n int, kinds *[]uint32) []string

const (
	// The largest buffer, and the largest one that works for a directory on another computer.
	watchBuffer        = 1024 * 1024
	watchBufferNetwork = 64 * 1024

	// Error codes of Windows, as rt/os_windows.blood returns them
	errorAccessDenied     = 0x10000 + 5
	errorInvalidParameter = 0x10000 + 87
	errorOperationAborted = 0x10000 + 995
	errorNotifyEnumDir    = 0x10000 + 1022

	actionAdded      = 1
	actionRemoved    = 2
	actionModified   = 3
	actionRenamedOld = 4
	actionRenamedNew = 5
)

type windowsBackend struct {
	watcherBase
}

func newWindowsBackend() *windowsBackend {
	b := &windowsBackend{}
	b.watcherBase.init(b)
	return b
}

func (b *windowsBackend) start() error {
	b.notifyStarted()
	return nil
}

func (b *windowsBackend) shutdown() {}

type windowsSubscription struct {
	backend  *windowsBackend
	dirWatch *dirWatch
	handle   int
	state    *[4]uint64
	buf      []byte
	done     chan struct{}

	mu      sync.Mutex
	stopped bool
}

// The first read starts here, so that no change after subscribe is missed.
func (b *windowsBackend) subscribe(w *dirWatch) error {
	s := &windowsSubscription{backend: b, dirWatch: w, state: new([4]uint64), buf: make([]byte, watchBuffer), done: make(chan struct{})}
	s.handle = watchOpen(w.physicalDir, s.state)
	if s.handle < 0 {
		return &dirWatchError{err: fmt.Errorf("invalid handle: %w", syscall.Errno(-s.handle)), dirWatch: w}
	}
	if err := s.read(); err != nil {
		watchClose(s.handle, s.state)
		return err
	}
	w.state = s
	go s.run()
	return nil
}

func (b *windowsBackend) closeWatch(w *dirWatch) error {
	s, _ := w.state.(*windowsSubscription)
	w.state = nil
	if s != nil {
		s.stop()
		<-s.done
	}
	return nil
}

// read asks for the next changes and returns nil, or an error if there won't be any. After nil somebody
// has to call watchWait before anything is closed: until then Windows can write to the buffer. The lock
// makes sure that stop ends every read that starts.
func (s *windowsSubscription) read() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return errStopped
	}
	e := watchStart(s.handle, s.dirWatch.recursive, s.state, s.buf)
	if e == -errorInvalidParameter && len(s.buf) > watchBufferNetwork {
		s.buf = s.buf[:watchBufferNetwork]
		e = watchStart(s.handle, s.dirWatch.recursive, s.state, s.buf)
	}
	if e < 0 {
		return &dirWatchError{err: errors.New("failed to read changes"), dirWatch: s.dirWatch}
	}
	return nil
}

var errStopped = errors.New("the watch has stopped")

func (s *windowsSubscription) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		watchCancel(s.handle)
	}
}

func (s *windowsSubscription) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

func (s *windowsSubscription) run() {
	defer close(s.done)
	defer watchClose(s.handle, s.state)
	for {
		n := watchWait(s.handle, s.state)
		if s.isStopped() || !s.deliver(n) {
			return
		}
		if err := s.read(); err != nil {
			// The directory can be gone.
			if err != errStopped && !s.gone() {
				s.fatal(err)
			}
			return
		}
	}
}

func (s *windowsSubscription) fatal(err error) {
	go s.backend.handleWatcherError(&dirWatchError{err: err, dirWatch: s.dirWatch})
	s.stop()
}

// gone reports whether the directory was deleted, and tells those who watch it.
func (s *windowsSubscription) gone() bool {
	w := s.dirWatch
	if info, err := os.Stat(w.physicalDir); err == nil && info.IsDir() {
		return false
	}
	w.events.remove(w.dir)
	w.events.setError(fmt.Errorf("%w: watched directory removed", ErrWatchTerminated))
	w.notify()
	s.stop()
	return true
}

// deliver passes on what a read brought: n bytes, or an error. It returns false if the watch is over.
func (s *windowsSubscription) deliver(n int) bool {
	w := s.dirWatch
	switch {
	case n == 0 || n == -errorNotifyEnumDir: // too much for the buffer
		w.events.setError(ErrOverflow)
		w.notify()
		return true
	case n == -errorOperationAborted:
		return false
	case n == -errorAccessDenied && s.gone():
		return false
	case n < 0:
		s.fatal(errors.New("unknown error"))
		return false
	}
	var kinds []uint32
	for i, name := range watchNames(s.buf, n, &kinds) {
		path := w.dir + `\` + name
		switch kinds[i] {
		case actionAdded, actionRenamedNew:
			// Also if it is gone already: then its deletion follows, and the two cancel out.
			w.events.create(path)
		case actionModified:
			if info, err := os.Stat(w.physicalDir + `\` + name); err == nil && !info.IsDir() {
				w.events.update(path)
			}
		case actionRemoved, actionRenamedOld:
			seq := w.events.removeAndGetSequence(path)
			w.terminateCallbacksForDeletedRoot(path, seq, fmt.Errorf("%w: watched directory removed", ErrWatchTerminated))
		}
	}
	w.notify()
	return true
}
