package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	m := map[struct{}]int{}
	m[struct{}{}] = 5
	out("len=" + strconv.Itoa(len(m)) + " val=" + strconv.Itoa(m[struct{}{}]))
}
