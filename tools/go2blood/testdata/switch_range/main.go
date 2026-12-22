package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// 1. fallthrough with shadowed variable in case 1 and case 2
	v := 1
	switch v {
	case 1:
		x := 10
		out("c1=" + strconv.Itoa(x))
		fallthrough
	case 2:
		x := 20
		out("c2=" + strconv.Itoa(x))
	}

	// 2. var i int32; for i = range 3
	var i int32
	sum := int32(0)
	for i = range 3 {
		sum += i
	}
	out("range_i32=" + strconv.Itoa(int(sum)))
}
