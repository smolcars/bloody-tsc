// sync.Map while many goroutines read and write it: what was stored is there at once, for everybody.
package main

import "sync"

type name struct{ s string }

func main() {
	const workers, keys = 8, 200
	var m sync.Map
	var wg sync.WaitGroup
	var lost, wrong [workers]int
	for w := range workers {
		wg.Go(func() {
			for i := range keys {
				own := w*1000 + i
				if _, ok := m.Load(own); ok {
					wrong[w]++
				}
				m.Store(own, i)
				if v, ok := m.Load(own); !ok || v.(int) != i {
					lost[w]++
				}
				// All of them add these, and only one wins.
				if v, _ := m.LoadOrStore(name{"shared"}, "first"); v.(string) != "first" {
					wrong[w]++
				}
				for {
					n, _ := m.LoadOrStore("count", 0)
					if m.CompareAndSwap("count", n, n.(int)+1) {
						break
					}
				}
				// Old keys are read often, so there is a copy that has them.
				for j := range i {
					if v, ok := m.Load(w*1000 + j); ok != (j%3 != 0) || ok && v.(int) != j {
						lost[w]++
					}
				}
				if i%3 == 0 {
					if v, ok := m.LoadAndDelete(own); !ok || v.(int) != i {
						lost[w]++
					}
					if _, ok := m.Load(own); ok {
						wrong[w]++
					}
				}
			}
		})
	}
	wg.Wait()
	for w := range workers {
		println(w, lost[w], wrong[w])
	}
	count, _ := m.Load("count")
	n, sum := 0, 0
	m.Range(func(k, v any) bool {
		if k, ok := k.(int); ok {
			n++
			sum += k * v.(int)
		}
		return true
	})
	println(count.(int), n, sum)

	// A key that comes back after it was deleted, with and without a copy that knows it.
	for range 3 {
		for range 500 {
			m.Load("nobody")
		}
		m.Delete("again")
		_, before := m.Load("again")
		m.Store("again", 1)
		v, after := m.Load("again")
		old, had := m.Swap("again", 2)
		println(before, v.(int), after, old.(int), had, m.CompareAndDelete("again", 1), m.CompareAndDelete("again", 2))
	}
	m.Clear()
	_, ok := m.Load("count")
	m.Store("count", 5)
	v, _ := m.Load("count")
	println(ok, v.(int))

	// Clear takes all keys away at once, also for those who read without the lock.
	var all sync.Map
	const many = 200000
	for i := range many {
		all.Store(i, i)
	}
	for i := range many + 1 {
		all.Load(i)
	}
	wg.Go(all.Clear)
	for {
		if _, ok := all.Load(0); !ok {
			break
		}
	}
	left := 0
	for i := many - 1; i > 0; i-- {
		if _, ok := all.Load(i); ok {
			left++
		}
	}
	wg.Wait()
	println(left)
}
