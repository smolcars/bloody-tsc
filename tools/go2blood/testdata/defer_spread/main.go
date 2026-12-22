package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func add(a, b int) {
	out("add=" + strconv.Itoa(a+b))
}

func two() (int, int) { return 3, 4 }

func main() {
	defer add(two())
}
