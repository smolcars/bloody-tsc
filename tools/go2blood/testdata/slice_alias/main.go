package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {

	// 2. call.go appendCall chains .push() for 2-3 args, corrupting shared backing array
	s := make([]int, 1, 2)
	other := s[:2]
	other[1] = 77
	u := append(s, 10, 20)
	out("multi_append: other[1]=" + strconv.Itoa(other[1]) + " u=" + strconv.Itoa(u[0]) + "," + strconv.Itoa(u[1]) + "," + strconv.Itoa(u[2]))
}
