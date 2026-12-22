// Hashes of all lengths up to 5,000 bytes, at different alignments.
package main

import (
	"fmt"

	"github.com/zeebo/xxh3"
)

func main() {
	data := make([]byte, 5100)
	x := uint32(1)
	for i := range data {
		x = x*1664525 + 1013904223
		data[i] = byte(x >> 24)
	}
	for n := range 5000 {
		b := data[n%7 : n%7+n]
		h := xxh3.New()
		h.WriteString(string(b[:n/2]))
		h.Write(b[n/2:])
		fmt.Printf("%d %x %x %x %x %x\n", n, xxh3.Hash(b), xxh3.Hash128(b).Bytes(), xxh3.HashString(string(b)), xxh3.HashString128(string(b)), h.Sum128())
	}
}
