// Package runtime replaces Go's: what programs can ask or tell the runtime. The runtime itself is in
// rt/. There is no garbage collector, so most of this does nothing.
package runtime

//blood:rt.native.system
func system() int

// GOOS is a variable, so that one translated program works on all systems.
var GOOS = [...]string{"linux", "darwin", "windows"}[system()]

//blood:rt.is_arm
func isARM() bool

var GOARCH = arch()

func arch() string {
	if isARM() {
		return "arm64"
	}
	return "amd64"
}

const Compiler = "gc"

func Version() string { return "go1.27" }

func GOROOT() string { return "" }

// An Error is a panic of the runtime.
type Error interface {
	error
	RuntimeError()
}

// panicError is what recover gives for a panic of the runtime itself.
type panicError string

func (e panicError) Error() string { return string(e) }

func (e panicError) RuntimeError() {}

//blood:rt.processors
func NumCPU() int

//blood:rt.max_running
func GOMAXPROCS(n int) int

func SetDefaultGOMAXPROCS() { GOMAXPROCS(NumCPU()) }

func NumGoroutine() int { return 1 }

func NumCgoCall() int64 { return 0 }

//blood:rt.yield_now
func Gosched()

func GC() {}

func Breakpoint() {}

func LockOSThread() {}

func UnlockOSThread() {}

func KeepAlive(x any) {}

func SetFinalizer(obj any, finalizer any) {}

// A Cleanup would run after its object is gone, which never happens.
type Cleanup struct{}

func (c Cleanup) Stop() {}

func AddCleanup[T, S any](ptr *T, cleanup func(S), arg S) Cleanup { return Cleanup{} }

// Pinner has nothing to do: objects do not move.
type Pinner struct{}

func (p *Pinner) Pin(pointer any) {}

func (p *Pinner) Unpin() {}

// MemStats has only the fields that can be told.
type MemStats struct {
	Alloc, TotalAlloc, Sys, Lookups, Mallocs, Frees                    uint64
	HeapAlloc, HeapSys, HeapIdle, HeapInuse, HeapReleased, HeapObjects uint64
	StackInuse, StackSys, MSpanInuse, MSpanSys, MCacheInuse, MCacheSys uint64
	BuckHashSys, GCSys, OtherSys, NextGC, LastGC, PauseTotalNs         uint64
	PauseNs, PauseEnd                                                  [256]uint64
	NumGC, NumForcedGC                                                 uint32
	GCCPUFraction                                                      float64
	EnableGC, DebugGC                                                  bool
}

//blood:rt.heap_used
func heapUsed() uint64

func ReadMemStats(m *MemStats) {
	n := heapUsed()
	*m = MemStats{Alloc: n, TotalAlloc: n, Sys: n, HeapAlloc: n, HeapSys: n, HeapInuse: n}
}

var MemProfileRate int

func SetBlockProfileRate(rate int) {}

func SetMutexProfileFraction(rate int) int { return 0 }

func SetCPUProfileRate(hz int) {}

// There is no record of the calls that lead to a place.

func Caller(skip int) (pc uintptr, file string, line int, ok bool) { return 0, "", 0, false }

func Callers(skip int, pc []uintptr) int { return 0 }

func Stack(buf []byte, all bool) int { return 0 }

type Func struct{}

func FuncForPC(pc uintptr) *Func { return nil }

func (f *Func) Name() string { return "" }

func (f *Func) Entry() uintptr { return 0 }

func (f *Func) FileLine(pc uintptr) (file string, line int) { return "", 0 }

type Frame struct {
	PC       uintptr
	Func     *Func
	Function string
	File     string
	Line     int
	Entry    uintptr
}

type Frames struct{}

func CallersFrames(callers []uintptr) *Frames { return &Frames{} }

func (ci *Frames) Next() (frame Frame, more bool) { return Frame{}, false }

type StackRecord struct{ Stack0 [32]uintptr }

func (r *StackRecord) Stack() []uintptr { return nil }

type BlockProfileRecord struct {
	Count  int64
	Cycles int64
	StackRecord
}

type MemProfileRecord struct {
	AllocBytes, FreeBytes     int64
	AllocObjects, FreeObjects int64
	Stack0                    [32]uintptr
}

// PanicNilError is what recover returns for panic(nil).
type PanicNilError struct{}

func (*PanicNilError) Error() string {
	return "panic called with nil argument (obsolete and disabled by GODEBUG=panicnil=1)"
}

func (*PanicNilError) RuntimeError() {}
