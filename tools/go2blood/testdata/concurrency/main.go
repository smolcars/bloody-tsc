package main

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	runtime.GOMAXPROCS(4)

	// 1. Mutex + concurrent heap allocations + slices + maps
	var mu sync.Mutex
	total := 0
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := make(map[int]string)
			var s []int
			for i := 0; i < 200; i++ {
				m[i] = "v" + strconv.Itoa(g*1000+i)
				s = append(s, i)
			}
			mu.Lock()
			total += len(m) + len(s)
			mu.Unlock()
		}()
	}
	wg.Wait()
	out("mutex_total=" + strconv.Itoa(total))

	// 2. RWMutex stress (writers + readers)
	var rw sync.RWMutex
	shared := 0
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if g%2 == 0 {
					rw.Lock()
					shared++
					rw.Unlock()
				} else {
					rw.RLock()
					_ = shared
					rw.RUnlock()
				}
			}
		}()
	}
	wg.Wait()
	out("rw_shared=" + strconv.Itoa(shared))

	// 3. Cond broadcast + signal
	var cmu sync.Mutex
	cond := sync.NewCond(&cmu)
	ready := false
	woken := atomic.Int64{}
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmu.Lock()
			for !ready {
				cond.Wait()
			}
			cmu.Unlock()
			woken.Add(1)
		}()
	}
	cmu.Lock()
	ready = true
	cond.Broadcast()
	cmu.Unlock()
	wg.Wait()
	out("cond_woken=" + strconv.FormatInt(woken.Load(), 10))

	// 4. Once + OnceValue
	var once sync.Once
	onceCount := atomic.Int64{}
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			once.Do(func() { onceCount.Add(1) })
		}()
	}
	wg.Wait()
	out("once=" + strconv.FormatInt(onceCount.Load(), 10))

	// 5. Pool + sync.Map + atomic
	pool := sync.Pool{New: func() any { return 42 }}
	v := pool.Get().(int)
	pool.Put(99)
	v2 := pool.Get().(int)
	out("pool=" + strconv.Itoa(v) + "," + strconv.Itoa(v2))

	var sm sync.Map
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				sm.Store(g*100+i, i)
			}
		}()
	}
	wg.Wait()
	smCount := 0
	sm.Range(func(k, v any) bool { smCount++; return true })
	out("smap=" + strconv.Itoa(smCount))

	// 6. Channels (unbuffered + buffered + select + close)
	ch1 := make(chan int)
	ch2 := make(chan int, 4)
	go func() {
		for i := 1; i <= 50; i++ {
			ch1 <- i
		}
		close(ch1)
	}()
	go func() {
		for i := 1; i <= 50; i++ {
			ch2 <- i * 10
		}
		close(ch2)
	}()
	sum := 0
	open1, open2 := true, true
	for open1 || open2 {
		select {
		case x, ok := <-ch1:
			if !ok {
				open1 = false
				ch1 = nil
			} else {
				sum += x
			}
		case x, ok := <-ch2:
			if !ok {
				open2 = false
				ch2 = nil
			} else {
				sum += x
			}
		}
	}
	out("chan_sum=" + strconv.Itoa(sum))
}
