// Many goroutines that wait for the few that work: more than the system may allow threads.
package main

import "sync"

func main() {
	free := make(chan int, 4)
	for i := range 4 {
		free <- i
	}
	var mu sync.Mutex
	var wait sync.WaitGroup
	sum := 0
	for i := range 3000 {
		wait.Go(func() {
			place := <-free
			x := i
			for range 20000 {
				x = (x*31 + 7) % 1000003
			}
			mu.Lock()
			sum += x
			mu.Unlock()
			free <- place
		})
	}
	wait.Wait()
	println(sum)
}
