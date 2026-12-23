package watchmanager

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

// Nothing is ever freed, so a tsc that watches grows with every rebuild. When it is too large, it
// starts itself again in place of a rebuild. docs/DESIGN.md says what a user can notice of that.
//
// On Windows a process can't turn into another one. There the first process only waits for the one
// that watches, and then for the one that follows it.

const (
	// For the next process: the id of the process that waits (Windows), a line for "started again", and
	// the directories to watch. It is gone before anything else runs.
	handoverName = "BLOODY_TSC_WATCH"
	// For tests: how many bytes are too many. Each restart then says so on standard error.
	limitName = "BLOODY_TSC_WATCH_LIMIT"

	defaultLimit = 2 << 30
	// The longest variable of Windows is 32767 characters.
	handoverLimit = 30000

	// The exit status on Windows that means: go on with the process that has the rest as its id.
	statusNext     = 0x40000000
	statusNextMask = 0xc0000000
)

type handover struct {
	parent    int
	restarted bool
	dirs      map[tspath.RootedDirectoryPath]bool // true: with everything below
}

var (
	received = receive()
	current  *WatchManager
	// What was in use after the first build.
	firstBuild uint64
)

func receive() handover {
	text := os.Getenv(handoverName)
	os.Unsetenv(handoverName)
	lines := strings.Split(text, "\n")
	h := handover{restarted: len(lines) > 1, dirs: map[tspath.RootedDirectoryPath]bool{}}
	h.parent, _ = strconv.Atoi(lines[0])
	for _, line := range lines[1:] {
		if len(line) > 1 {
			h.dirs[tspath.RootedDirectoryPathFromAbsolute(line[1:])] = line[0] == 'r'
		}
	}
	return h
}

func Restarted() bool { return received.restarted }

// NewWatchManager watches what the process before this one did, before any file is read. Otherwise a
// change during the first build would be missed.
//
//overlay:was newWatchManager
func NewWatchManager(warnWriter io.Writer, dirExists func(tspath.RootedDirectoryPath) bool, caseSensitivity tspath.CaseSensitivity) *WatchManager {
	wm := newWatchManager(warnWriter, dirExists, caseSensitivity)
	current = wm
	if received.restarted {
		for dir := range received.dirs {
			if !dirExists(dir) {
				delete(received.dirs, dir)
			}
		}
		wm.EnsureDefaultBackend()
		// After an error the first build watches them, and reports it.
		_ = wm.ReconcileWatches(received.dirs)
	}
	return wm
}

func used() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse
}

func BuildDone() {
	if firstBuild == 0 {
		firstBuild = used()
	}
}

// execUnlessSignal turns this process into another program. It does not after Ctrl+C, which would be lost.
//
//blood:rt.native.exec_unless_signal
func execUnlessSignal(path string, args, env []string) int

// signalCame reports whether Ctrl+C was pressed.
//
//blood:rt.native.signal_came
func signalCame() bool

// RestartIfLarge returns if tsc is not too large, or can't be started. The caller holds the lock of the
// WatchManager.
func RestartIfLarge() {
	limit := max(defaultLimit, 2*firstBuild)
	if n, err := strconv.ParseUint(os.Getenv(limitName), 10, 64); err == nil {
		limit = n
	}
	if used() <= limit || runtime.GOOS == "windows" && received.parent == 0 {
		return
	}
	if os.Getenv(limitName) != "" {
		fmt.Fprintln(os.Stderr, "tsc starts again")
	}
	if runtime.GOOS == "windows" {
		p, err := start(current.handover())
		if err != nil {
			return
		}
		if signalCame() {
			_ = p.Kill()
			return
		}
		os.Exit(statusNext | p.Pid)
	}
	if path, err := os.Executable(); err == nil {
		execUnlessSignal(path, os.Args, append(os.Environ(), handoverName+"="+current.handover()))
	}
}

func (wm *WatchManager) handover() string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(received.parent))
	b.WriteString("\n")
	// Those with everything below first: the project is among them.
	for _, recursive := range []bool{true, false} {
		for _, w := range wm.watchedDirs {
			dir := w.dir.AsString()
			if w.recursive != recursive || strings.Contains(dir, "\n") || b.Len()+len(dir)+2 > handoverLimit {
				continue
			}
			b.WriteString("\n")
			if recursive {
				b.WriteString("r")
			} else {
				b.WriteString("-")
			}
			b.WriteString(dir)
		}
	}
	return b.String()
}

func start(handover string) (*os.Process, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.StartProcess(path, os.Args, &os.ProcAttr{
		Env:   append(os.Environ(), handoverName+"="+handover),
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
	})
}

// Supervise makes the first process on Windows the one that waits. It never returns there. Ctrl+C
// reaches all processes of the console: the one that watches ends, and its status is that of this one.
func Supervise() {
	if runtime.GOOS != "windows" {
		return
	}
	if received.parent != 0 {
		// Whoever ends the first process means this one.
		if p, err := os.FindProcess(received.parent); err == nil {
			go func() {
				_, _ = p.Wait()
				os.Exit(1)
			}()
		}
		return
	}
	p, err := start(strconv.Itoa(os.Getpid()))
	if err != nil {
		return
	}
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		// A process that has just been started may have missed it.
		time.Sleep(2 * time.Second)
		os.Exit(1)
	}()
	for {
		state, err := p.Wait()
		if err != nil {
			os.Exit(1)
		}
		status := state.ExitCode()
		if status&statusNextMask != statusNext {
			os.Exit(status)
		}
		if p, err = os.FindProcess(status &^ statusNextMask); err != nil {
			os.Exit(1)
		}
		if signalCame() {
			_ = p.Kill()
			os.Exit(1)
		}
	}
}
