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
	var mu sync.Mutex
	var wg sync.WaitGroup
	total := 0
	for g := 0; g < 4; g++ {
		g := g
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
}
