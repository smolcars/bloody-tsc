package main

import (
	"runtime"
	"sync"
	"sync/atomic"
)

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
}
