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

func testRangeReturnWithDefer() (res int) {
	defer func() { res += 100 }()
	for v := range seq {
		if v == 2 {
			return v
		}
	}
	return 0
}

func main() {
	out("res=" + strconv.Itoa(testRangeReturnWithDefer()))
}
