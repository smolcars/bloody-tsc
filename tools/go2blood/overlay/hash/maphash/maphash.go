// Package maphash hashes strings like the runtime's maps. Unlike in Go, the hashes are the same in
// every run.
package maphash

import "sync/atomic"

type Seed struct{ s uint64 }

var seeds atomic.Uint64

func MakeSeed() Seed { return Seed{seeds.Add(1)} }

//blood:rt.native.hash_string
func hashString(s string) uint64

func String(seed Seed, s string) uint64 {
	if seed.s == 0 {
		panic("maphash: use of uninitialized Seed")
	}
	h := hashString(s) ^ seed.s*0x9e3779b97f4a7c15
	h = (h ^ h>>32) * 0xd6e8feb86659fd93
	return h ^ h>>32
}
