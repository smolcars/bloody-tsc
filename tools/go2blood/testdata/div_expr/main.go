package main

import (
	"math"
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	x := int64(math.MinInt64)
	n := int64(2)
	q := x / (1 - n)
	r := x % (1 - n)
	out("q=" + strconv.FormatInt(q, 10) + " r=" + strconv.FormatInt(r, 10))
}
