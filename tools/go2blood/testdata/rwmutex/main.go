package main

import (
	"os"
	"runtime"
	"strconv"
	"sync"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	runtime.GOMAXPROCS(4)
	var rw sync.RWMutex
	var wg sync.WaitGroup
	shared := 0
	for g := 0; g < 4; g++ {
		g := g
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
}
