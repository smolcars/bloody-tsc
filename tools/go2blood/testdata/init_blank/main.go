package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

var ran int

var _ = func() int {
	ran++
	return 1
}()

func main() {
	out("ran=" + strconv.Itoa(ran))
}
