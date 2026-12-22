// Command sync1 checks select, Gosched and the profiles.
package main

import (
	"fmt"
	"runtime"
	"runtime/pprof"
	"sync/atomic"
)

// Both cases send to one channel. The case that runs is the one whose value arrived.
func sameSend(wait bool) bool {
	ch, done := make(chan int), make(chan int)
	go func() {
		if wait {
			runtime.Gosched()
		}
		done <- <-ch
	}()
	select {
	case ch <- 1:
		return <-done == 1
	case ch <- 2:
		return <-done == 2
	}
}

// Receives from one channel twice, from one that is nil, and from a closed one.
func sameReceive() (sum int) {
	ch, quit := make(chan int), make(chan bool)
	var none chan int
	go func() {
		for i := range 100 {
			ch <- i
		}
		close(quit)
	}()
	for {
		select {
		case <-none:
			return -1
		case v := <-ch:
			sum += v
		case v := <-ch:
			sum += v
		case _, ok := <-quit:
			if ok {
				return -2
			}
			return sum
		}
	}
}

func main() {
	for _, limit := range []int{1, 2, 8} {
		runtime.GOMAXPROCS(limit)
		good := 0
		for i := range 3000 {
			if sameSend(i%2 == 0) {
				good++
			}
		}
		fmt.Println("select", limit, good, sameReceive())
		var ready atomic.Int32
		for range 20 {
			go func() {
				n := ready.Add(1)
				for ready.Load() < 20 {
					runtime.Gosched()
				}
				ready.Add(n - n)
			}()
		}
		for ready.Load() < 20 {
			runtime.Gosched()
		}
		fmt.Println("gosched", ready.Load())
	}
	// The one difference that is meant: there are no profiles yet.
	err := pprof.Lookup("heap").WriteTo(nowhere{}, 0)
	fmt.Println("profile", err == nil || err.Error() == "profiling is not supported yet")
}

type nowhere struct{}

func (nowhere) Write(p []byte) (int, error) { return len(p), nil }
