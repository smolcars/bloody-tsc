// Profiles: real ones can't be compared, but they must be made, and hold a time and a size.
package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"runtime/pprof"
	"time"
)

func check(name string, profile []byte) {
	r, err := gzip.NewReader(bytes.NewReader(profile))
	if err != nil {
		fmt.Println(name, err)
		return
	}
	data, err := io.ReadAll(r)
	fmt.Println(name, len(data) > 0, err)
}

func main() {
	var b bytes.Buffer
	fmt.Println(pprof.StartCPUProfile(&b))
	fmt.Println(pprof.StartCPUProfile(&b))
	n := 0
	for start := time.Now(); time.Since(start) < 50*time.Millisecond; {
		n++
	}
	pprof.StopCPUProfile()
	pprof.StopCPUProfile()
	check("cpu", b.Bytes())
	if len(os.Args) > 1 {
		os.WriteFile(os.Args[1], b.Bytes(), 0o666)
	}
	b.Reset()
	fmt.Println(pprof.Lookup("allocs").WriteTo(&b, 0))
	check("allocs", b.Bytes())
	b.Reset()
	fmt.Println(pprof.WriteHeapProfile(&b))
	check("heap", b.Bytes())
}
