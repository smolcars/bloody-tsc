// Loops over the iterators of slices and maps, which become plain loops, and appended room.
package main

import (
	"maps"
	"slices"
)

type list []string

func last(xs list, want string) int {
	for i, x := range slices.Backward(xs) {
		if x == want {
			return i
		}
	}
	return -1
}

func main() {
	xs := list{"a", "b", "c", "b"}
	println(last(xs, "b"), last(xs, "z"))
	for i := range slices.Backward(xs) {
		if i == 2 {
			continue
		}
		print(i, " ")
	}
	var x string
	var i int
	for i, x = range slices.All(xs) {
		if i == 1 {
			break
		}
	}
	println(i, x)
	for x := range slices.Values(xs[1:]) {
		print(x)
	}
	n := 0
	for range slices.Values(xs) {
		n++
	}
	for range slices.Backward(xs) {
		n++
	}
	println(n)
	m := map[string]int{"x": 1}
	for k := range maps.Keys(m) {
		print(k, " ")
	}
	for v := range maps.Values(m) {
		print(v, " ")
	}
	for k, v := range maps.All(m) {
		println(k, v)
	}
	var fs []func() int
	for i, x := range slices.Backward(xs) {
		fs = append(fs, func() int { return i*10 + len(x) })
	}
	for _, f := range fs {
		print(f(), " ")
	}
outer:
	for i := range slices.Backward(xs) {
		for x := range slices.Values(xs) {
			if x == "b" {
				continue outer
			}
			print(i, x, " ")
		}
	}
	println()

	s := make([]int, 2, 10)
	s[0], s[1] = 1, 2
	t := append(s, 7)
	u := append(s, make([]int, 3)...)
	println(len(u), cap(u), u[2], t[2])
	g := slices.Grow(s, 20)
	println(len(g), cap(g) >= 22, g[1])
	n = -1
	func() {
		defer func() { println(recover() != nil) }()
		s = append(s, make([]int, n)...)
	}()
}
