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
	var cmu sync.Mutex
	cond := sync.NewCond(&cmu)
	ready := false
	woken := atomic.Int64{}
	var wg sync.WaitGroup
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
	signals(cond, &cmu)
}

// signals checks that each Signal wakes one goroutine, the one that has waited longest. None of them looks why it woke.
func signals(cond *sync.Cond, mu *sync.Mutex) {
	const waiters = 4
	wrong := 0
	for range 2000 {
		started := 0
		var woken []int
		until := func(done func() bool) {
			for {
				mu.Lock()
				ok := done()
				mu.Unlock()
				if ok {
					return
				}
				runtime.Gosched()
			}
		}
		for g := range waiters {
			go func() {
				mu.Lock()
				started++
				cond.Wait()
				woken = append(woken, g)
				mu.Unlock()
			}()
			until(func() bool { return started == g+1 })
		}
		for n := 1; n <= waiters; n++ {
			cond.Signal()
			until(func() bool { return len(woken) >= n })
			mu.Lock()
			if len(woken) != n || woken[n-1] != n-1 {
				wrong++
			}
			mu.Unlock()
		}
		cond.Signal() // Nobody waits.
	}
	out("wrong=" + strconv.Itoa(wrong))
}
