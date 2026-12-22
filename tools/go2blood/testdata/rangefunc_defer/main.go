package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func seq(yield func(int) bool) {
	for i := 1; i <= 3; i++ {
		if !yield(i) {
			return
		}
	}
}

func testRangeDefer() {
	for v := range seq {
		v := v
		defer out("defer:" + strconv.Itoa(v))
		out("body:" + strconv.Itoa(v))
	}
	out("after_loop")
}

func main() {
	testRangeDefer()
}
