package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	a := [2]string{"a", "b"}
	b := [2]string{"a", "b"}
	out("eq=" + strconv.FormatBool(a == b))
}
