package main

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/internal/core"
)

// The groups of the compiler: see the overlay.
func groups() {
	for _, limit := range []int{0, 1, 3} {
		var now, most, all atomic.Int64
		g := core.NewWorkGroup(limit)
		for range 50 {
			g.Queue(func() {
				n := now.Add(1)
				for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
				}
				g.Queue(func() { all.Add(1) })
				now.Add(-1)
			})
		}
		g.RunAndWait()
		println(limit, all.Load(), limit == 0 || most.Load() <= int64(limit))
	}
	defer func() { println(recover() != nil) }()
	core.NewWorkGroup(-1)
}

func main() {
	runtime.GOMAXPROCS(3)
	var wg sync.WaitGroup
	var a atomic.Int64
	var m sync.Mutex
	var sum int
	var once sync.Once
	var b int
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			once.Do(func() { b++ })
			for j := range 1000 {
				a.Add(1)
				m.Lock()
				sum += j + i
				m.Unlock()
			}
		}()
	}
	wg.Wait()
	println(a.Load(), sum, b)
	var h sync.Map
	h.Store("a", 42)
	v, ok := h.Load("a")
	println(v.(int), ok, h.CompareAndSwap("a", 42, 24))
	var p sync.Pool
	p.New = func() any { return 4 }
	println(p.Get().(int))
	groups()
}
