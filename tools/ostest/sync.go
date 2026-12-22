package main

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/internal/collections"
)

type counter struct {
	name string
	mu   sync.Mutex
	n    int
	hits atomic.Int64
	on   atomic.Bool
}

type point struct{ x, y int32 }

func testSync() {
	c := &counter{name: "c"}
	var wg sync.WaitGroup
	for range 500 {
		wg.Go(func() {
			for range 100 {
				c.mu.Lock()
				c.n++
				c.mu.Unlock()
				c.hits.Add(2)
			}
			c.on.Store(true)
		})
	}
	wg.Wait()
	println("mutex", c.name, c.n, c.hits.Load(), c.on.Load(), c.mu.TryLock(), c.mu.TryLock())

	var rw sync.RWMutex
	shared := map[string]int{}
	for i := range 50 {
		wg.Go(func() {
			if i%5 == 0 {
				rw.Lock()
				defer rw.Unlock()
				shared["a"]++
				shared["b"]++
			} else {
				rw.RLock()
				defer rw.RUnlock()
				if shared["a"] != shared["b"] {
					println("torn")
				}
			}
		})
	}
	wg.Wait()
	println("rwmutex", shared["a"], shared["b"])

	calls := 0
	value := sync.OnceValue(func() int { calls++; return 42 })
	var sum atomic.Int32
	for range 20 {
		wg.Go(func() { sum.Add(int32(value())) })
	}
	wg.Wait()
	a, b := sync.OnceValues(func() (string, error) { return "x", nil })()
	println("once", calls, sum.Load(), a, b == nil)

	pool := sync.Pool{New: func() any { return &point{1, 2} }}
	p := pool.Get().(*point)
	p.x = 7
	pool.Put(p)
	println("pool", p.x, pool.Get().(*point) != nil)

	var m sync.Map
	m.Store("one", 1)
	m.Store(2, "two")
	m.Store(p, "point")
	v, ok := m.Load(p)
	_, none := m.Load(&point{4, 3})
	println("map", v.(string), ok, none)
	old, loaded := m.LoadOrStore("one", 5)
	println("map", old.(int), loaded)
	n := 0
	m.Range(func(k, v any) bool { n++; m.Delete(k); return true })
	_, ok = m.Load("one")
	println("map", n, ok)

	var typed collections.SyncMap[point, int]
	typed.Store(point{3, 4}, 7)
	seven, ok := typed.Load(point{3, 4})
	_, none = typed.Load(point{4, 3})
	one, loaded := typed.LoadOrStore(point{1, 1}, 1)
	println("syncmap", seven, ok, none, one, loaded, typed.Size(), len(typed.Clone().ToMap()))

	cond := sync.NewCond(&sync.Mutex{})
	turn := 0
	for i := range 10 {
		wg.Go(func() {
			cond.L.Lock()
			for turn != 9-i {
				cond.Wait()
			}
			turn++
			cond.Broadcast()
			cond.L.Unlock()
		})
	}
	wg.Wait()
	println("cond", turn)

	var ptr atomic.Pointer[point]
	println("pointer", ptr.Load() == nil, ptr.CompareAndSwap(nil, p), ptr.Load().x, ptr.Swap(nil) == p)
	var any atomic.Value
	any.Store("text")
	println("value", any.Load().(string), any.CompareAndSwap("text", "next"), any.Load().(string))
	var u atomic.Uint32
	u.Store(0b1100)
	println("bits", u.And(0b0110), u.Or(1), u.Load(), u.Add(^uint32(0)))
	println("runtime", runtime.NumCPU() > 0, runtime.GOMAXPROCS(0) == runtime.NumCPU(), runtime.GOOS, runtime.GOARCH)
}

func testChannels() {
	squares := make(chan int)
	done := make(chan struct{})
	go func() {
		for i := range 5 {
			squares <- i * i
		}
		close(squares)
	}()
	for s := range squares {
		println("square", s)
	}
	s, ok := <-squares
	println("closed", s, ok)

	// A semaphore, as in core.LimitedSemaphore.
	slots := make(chan struct{}, 3)
	var wg sync.WaitGroup
	var running, most atomic.Int32
	for range 100 {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			n := running.Add(1)
			for {
				m := most.Load()
				if n <= m || most.CompareAndSwap(m, n) {
					break
				}
			}
			running.Add(-1)
		})
	}
	wg.Wait()
	println("semaphore", most.Load() <= 3, len(slots), cap(slots))

	// Both sides select.
	data, quit := make(chan string), make(chan bool)
	go func() {
		for _, x := range []string{"a", "b", "c"} {
			select {
			case data <- x:
			case <-quit:
			}
		}
		close(done)
	}()
	got := ""
loop:
	for {
		select {
		case x := <-data:
			got += x
		case <-done:
			break loop
		}
	}
	println("select", got)
	select {
	case x, ok := <-data:
		println("never", x, ok)
	default:
		println("default")
	}
	select {
	case x, ok := <-done:
		println("closed", x == struct{}{}, ok)
	default:
		println("never")
	}
}
