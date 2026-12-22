package main

import "sync"

type K struct{ n int }

func main() {
	a := K{3}
	b := K{3}
	println(any(a) == any(b))
	m := map[any]int{a: 1}
	m[b]++
	println(len(m), m[a])
	var s sync.Map
	s.Store(a, 1)
	_, ok := s.Load(b)
	println(ok)
}
