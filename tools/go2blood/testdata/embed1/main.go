// The files that are part of a program: packed ones, one that doesn't get smaller, a short one and an empty one.
package main

import (
	_ "embed"
	"sync"
)

//go:embed mixed.txt
var mixed string

var mixed_file = 4 // The name of nothing else

//go:embed noise.txt
var noise string

//go:embed short.txt
var from string // A keyword of Blood

var from_file = 5

//go:embed empty.txt
var empty string

func show(name string, text string) {
	sum := uint32(0)
	for i := range len(text) {
		sum = sum*31 + uint32(text[i])
	}
	println(name, len(text), sum, text[:min(len(text), 20)], text[max(len(text)-20, 0):])
}

func main() {
	var wait sync.WaitGroup
	lengths := make([]int, 4)
	for i := range lengths {
		wait.Go(func() { lengths[i] = len(mixed) })
	}
	wait.Wait()
	println(lengths[0], lengths[1], lengths[2], lengths[3])
	for range 2 {
		show("mixed", mixed)
		show("noise", noise)
		show("short", from)
		show("empty", empty)
	}
	println(from+empty == "abc", mixed[300:310], mixed_file, from_file)
}
