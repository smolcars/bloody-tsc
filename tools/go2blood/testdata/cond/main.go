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
}
