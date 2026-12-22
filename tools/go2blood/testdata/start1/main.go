// The arguments and the clock are read before main, while the first thread is still being made.
package main

import (
	"fmt"
	"os"
	"time"
)

var start = time.Now()

func main() {
	fmt.Println(len(os.Args), time.Since(start) >= 0, start.Year() >= 2026)
	time.Sleep(time.Millisecond)
	fmt.Println(time.Since(start) >= time.Millisecond, time.Duration(1500)*time.Millisecond)
}
