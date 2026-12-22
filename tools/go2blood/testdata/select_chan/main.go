package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// select with two cases on the same channel (aliased c1 == c2)
	c := make(chan int)
	done := make(chan int)
	go func() {
		v := <-c
		done <- v
	}()
	c1, c2 := c, c
	chosen := 0
	select {
	case c1 <- 1:
		chosen = 1
	case c2 <- 2:
		chosen = 2
	}
	got := <-done
	out("match=" + strconv.FormatBool(chosen == got))
}
