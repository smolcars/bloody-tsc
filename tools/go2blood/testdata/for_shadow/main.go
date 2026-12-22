package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// 1. Classic for-loop variable shadowing: i := i
	count := 0
	for i := 0; i < 3; i++ {
		i := i
		count += i + 1
		if count > 10 {
			out("for_shadow: INFINITE LOOP")
			break
		}
	}
	out("for_shadow_count=" + strconv.Itoa(count))

	// 2. Classic range-loop variable shadowing: i := i
	rcount := 0
	for i := range []int{10, 20, 30} {
		i := i
		rcount += i + 1
		if rcount > 10 {
			out("range_shadow: INFINITE LOOP")
			break
		}
	}
	out("range_shadow_count=" + strconv.Itoa(rcount))
}
