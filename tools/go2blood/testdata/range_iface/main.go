package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	var x any
	for _, x = range []int{10, 20} {
		out("v=" + strconv.Itoa(x.(int)))
	}
}
