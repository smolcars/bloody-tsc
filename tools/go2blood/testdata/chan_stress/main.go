package main

import (
	"os"
	"runtime"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	runtime.GOMAXPROCS(4)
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
