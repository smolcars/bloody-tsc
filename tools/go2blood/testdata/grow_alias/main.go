package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// Fill slice until len == cap (after push grew it so TB_GROWN is active)
	var a []int
	a = append(a, 1)
	for len(a) < cap(a) {
		a = append(a, 1)
	}
	b := a            // b aliases a, and len(a) == cap(a)
	c := append(a, 2) // Go MUST allocate a new backing array; Blood extends in place!
	c[0] = 99
	out("b[0]=" + strconv.Itoa(b[0]) + " c[0]=" + strconv.Itoa(c[0]))
}
