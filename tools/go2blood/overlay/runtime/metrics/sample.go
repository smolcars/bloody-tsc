// Package metrics replaces Go's, which reads them from its runtime. Only what can be told has a value.
package metrics

import "runtime"

// Sample captures a single metric sample.
type Sample struct {
	Name  string
	Value Value
}

// Read fills in the values. A name that is not known here gets one of kind KindBad, as in Go.
func Read(m []Sample) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	for i := range m {
		v := Value{kind: KindUint64}
		switch m[i].Name {
		case "/memory/classes/total:bytes", "/gc/heap/live:bytes":
			v.scalar = mem.HeapAlloc
		case "/sched/gomaxprocs:threads":
			v.scalar = uint64(runtime.GOMAXPROCS(0))
		default:
			v.kind = KindBad
		}
		m[i].Value = v
	}
}
