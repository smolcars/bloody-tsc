package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func pair() (int, string) { return 7, "ok" }

func main() {
	var a, b any = pair()
	out("a=" + strconv.Itoa(a.(int)) + " b=" + b.(string))
}
