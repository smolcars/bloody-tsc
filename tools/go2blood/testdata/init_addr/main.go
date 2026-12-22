package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type WithEmpty struct {
	a byte
	e struct{}
	b int64
}

type S struct {
	a byte
	b int32
}

var gs S

func init() {
	p := &gs.b
	*p = 77
}

func main() {
	// 1. init() taking address of unaligned struct field
	out("init_addr=" + strconv.Itoa(int(gs.b)))

	// 2. struct with zero-sized field layout
	w := &WithEmpty{a: 5, b: 123456789}
	out("empty_field=" + strconv.Itoa(int(w.a)) + "," + strconv.FormatInt(w.b, 10))
}
