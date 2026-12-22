package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type S struct{ x int }

var p = &S{x: 1}

func init() {
	p = &S{x: 2}
}

func main() {
	out("p.x=" + strconv.Itoa(p.x))
}
