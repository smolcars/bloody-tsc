package os

import (
	"errors"
	"internal/filepathlite"
	"strconv"
	"sync/atomic"
	"syscall"
)

// ids gets the process id, and what processWait wants.
//
//blood:rt.native.process_start
func processStart(path string, args, env []string, dir string, files []int, ids *[2]int64) int

//blood:rt.native.process_wait
func processWait(id int) int

// processOpen gets what processWait wants for a process that this one did not start.
//
//blood:rt.native.process_open
func processOpen(pid int) int

var (
	ErrProcessDone     = errors.New("os: process already finished")
	errProcessReleased = errors.New("os: process already released")
)

var (
	Interrupt Signal = syscall.SIGINT
	Kill      Signal = syscall.SIGKILL
)

type Signal interface {
	String() string
	Signal() // to distinguish from other Stringers
}

type ProcAttr struct {
	Dir   string
	Env   []string
	Files []*File
	Sys   *syscall.SysProcAttr
}

type Process struct {
	Pid   int
	id    int // for processWait
	state atomic.Uint32
}

const (
	processRuns = iota
	processDone
	processReleased
)

func Getpid() int { return syscall.Getpid() }

func StartProcess(name string, argv []string, attr *ProcAttr) (*Process, error) {
	if attr.Dir != "" {
		if _, err := Stat(attr.Dir); err != nil {
			pe := err.(*PathError)
			pe.Op = "chdir"
			return nil, pe
		}
	}
	env := attr.Env
	if env == nil {
		env = Environ()
	}
	files := make([]int, 0, len(attr.Files))
	for _, f := range attr.Files {
		files = append(files, int(f.Fd()))
	}
	path := name
	if windows {
		// The name counts from the new directory, as on other systems.
		if attr.Dir != "" && !filepathlite.IsAbs(name) && filepathlite.VolumeName(name) == "" {
			dir, err := fullPath(attr.Dir)
			if err != nil {
				return nil, &PathError{Op: "fork/exec", Path: name, Err: err}
			}
			if name != "" && IsPathSeparator(name[0]) {
				dir = filepathlite.VolumeName(dir)
			}
			path = joinPath(dir, name)
		}
		var line []byte
		for i, arg := range argv {
			if i > 0 {
				line = append(line, ' ')
			}
			line = appendEscapeArg(line, arg)
		}
		argv = []string{string(line)}
	}
	var ids [2]int64
	if e := processStart(path, argv, env, attr.Dir, files, &ids); e < 0 {
		return nil, pathError("fork/exec", name, e)
	}
	return &Process{Pid: int(ids[0]), id: int(ids[1])}, nil
}

// fullPath is only for the directory of a process.
func fullPath(path string) (string, error) {
	if filepathlite.IsAbs(path) {
		return path, nil
	}
	dir, err := Getwd()
	return joinPath(dir, path), err
}

func FindProcess(pid int) (*Process, error) {
	p := &Process{Pid: pid, id: processOpen(pid)}
	if p.id < 0 {
		return nil, NewSyscallError("OpenProcess", failed(p.id))
	}
	if syscall.Kill(pid, 0) == syscall.ESRCH && !windows {
		p.state.Store(processDone)
	}
	return p, nil
}

func (p *Process) Release() error {
	p.state.Store(processReleased)
	return nil
}

func (p *Process) Kill() error { return p.Signal(Kill) }

func (p *Process) Signal(sig Signal) error {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return errors.New("os: unsupported signal type")
	}
	switch {
	case p.state.Load() == processDone:
		return ErrProcessDone
	case p.state.Load() == processReleased:
		return errProcessReleased
	case p.Pid == 0:
		return errors.New("os: process not initialized")
	case windows && s != 0 && s != syscall.SIGKILL:
		return errors.ErrUnsupported
	}
	err := syscall.Kill(p.Pid, s)
	if err == syscall.ESRCH {
		return ErrProcessDone
	}
	return err
}

func (p *Process) Wait() (*ProcessState, error) {
	switch p.state.Load() {
	case processDone:
		return nil, ErrProcessDone
	case processReleased:
		return nil, syscall.EINVAL
	}
	status := processWait(p.id)
	if status < 0 {
		return nil, NewSyscallError("wait", failed(status))
	}
	p.state.Store(processDone)
	return &ProcessState{p.Pid, status}, nil
}

// ProcessState has the status in the form of Unix. Windows has exit codes of 32 bits.
type ProcessState struct {
	pid    int
	status int
}

func (p *ProcessState) Pid() int      { return p.pid }
func (p *ProcessState) Exited() bool  { return p.status&0x7f == 0 }
func (p *ProcessState) Success() bool { return p.status == 0 }
func (p *ProcessState) Sys() any      { return syscall.WaitStatus(p.status) }

func (p *ProcessState) ExitCode() int {
	if p == nil || !p.Exited() {
		return -1
	}
	return p.status >> 8
}

func (p *ProcessState) String() string {
	if p == nil {
		return "<nil>"
	}
	if p.Exited() {
		if code := p.ExitCode(); code >= 1<<16 {
			return "exit status 0x" + strconv.FormatUint(uint64(code), 16)
		}
		return "exit status " + strconv.Itoa(p.ExitCode())
	}
	s := "signal: " + syscall.WaitStatus(p.status).Signal().String()
	if p.status&0x80 != 0 {
		s += " (core dumped)"
	}
	return s
}

// appendEscapeArg is Go's: it writes an argument the way that programs on Windows read it.
func appendEscapeArg(b []byte, s string) []byte {
	if len(s) == 0 {
		return append(b, `""`...)
	}

	needsBackslash := false
	hasSpace := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\\':
			needsBackslash = true
		case ' ', '\t':
			hasSpace = true
		}
	}

	if !needsBackslash && !hasSpace {
		// No special handling required; normal case.
		return append(b, s...)
	}
	if !needsBackslash {
		// hasSpace is true, so we need to quote the string.
		b = append(b, '"')
		b = append(b, s...)
		return append(b, '"')
	}

	if hasSpace {
		b = append(b, '"')
	}
	slashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		default:
			slashes = 0
		case '\\':
			slashes++
		case '"':
			for ; slashes > 0; slashes-- {
				b = append(b, '\\')
			}
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	if hasSpace {
		for ; slashes > 0; slashes-- {
			b = append(b, '\\')
		}
		b = append(b, '"')
	}

	return b
}
