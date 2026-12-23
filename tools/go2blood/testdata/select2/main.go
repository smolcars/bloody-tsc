// Command select2 checks that every ready case of a select gets its turn.
package main

func main() {
	a, b, c := make(chan int, 1), make(chan int, 1), make(chan int, 1)
	a <- 1
	b <- 2
	var none chan int
	var got [5]int
	for range 1000 {
		select {
		case v := <-a:
			got[0]++
			a <- v
		case <-none:
			got[1]++
		case v, ok := <-b:
			if ok {
				got[2]++
			}
			b <- v
		case c <- 3:
			got[3]++
			<-c
		default:
			got[4]++
		}
	}
	println(got[0] > 50, got[1], got[2] > 50, got[3] > 50, got[4])
	// Those that are never ready must not give their turns to the next one.
	closed, turns := make(chan int), 0
	close(closed)
	for range 10000 {
		select {
		case <-closed:
			turns++
		case <-closed:
		case <-none:
		case <-none:
		case <-none:
		case <-none:
		case <-none:
		case <-none:
		case <-none:
		case <-none:
		}
	}
	println(turns > 4000, turns < 6000)
	// Two goroutines meet in selects.
	done := make(chan int)
	go func() {
		sum := 0
		for range 2000 {
			select {
			case v := <-none:
				sum += v
			case v := <-done:
				sum += v
			case v := <-a:
				sum += v
				a <- v
			}
		}
		close(c)
		for range done {
		}
	}()
	sent := 0
	for open := true; open; {
		select {
		case done <- 1:
			sent++
		case _, open = <-c:
		}
	}
	close(done)
	println(sent > 0)
}
