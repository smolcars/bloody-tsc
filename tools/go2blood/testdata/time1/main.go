// The clock is read before main, as the time package does, while the first thread is still being made.
package main

import (
	"fmt"
	"time"
)

var start = time.Now()

func main() {
	fmt.Println(time.Since(start) >= 0, start.Year() >= 2026)
	time.Sleep(time.Millisecond)
	fmt.Println(time.Since(start) >= time.Millisecond, time.Duration(1500)*time.Millisecond)
}
