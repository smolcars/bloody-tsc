// Command misc2 has small programs that were translated wrongly.
package main

import "unsafe"

type S int

func (S) Caller() { println("Caller") }

func literalsInLoops() {
	for i := 0; func(k int) bool { x := k; return x < 3 }(i); i++ {
		k := i * 10
		println(i, k)
	}
	for i := 0; i < 2; func(n int) { i += n }(1) {
		n := 5
		println(i, n)
	}
}

func pointerRange() {
	var none []*[2]int
	for i := range none[0] {
		println(i)
	}
	var p *[3]int
	for i := range p {
		println(i)
	}
	get := func() *[2]int { println("called"); return &[2]int{7, 8} }
	for i := range get() {
		println(i)
	}
	for i, v := range get() {
		println(i, v)
	}
}

func empty() {
	var a []struct{}
	a = append(a, struct{}{}, struct{}{}, struct{}{})
	println(len(a), cap(a))
	a = append(a, struct{}{})
	println(len(a), cap(a))
	a = append(a, make([]struct{}, 300)...)
	a = append(a, struct{}{})
	println(len(a), cap(a))
}

func shifts() {
	n := 0
	count := func() int { n++; return n }
	println(1<<count(), 256>>count(), n)
}

func outside() (s string) {
	defer func() {
		if recover() != nil {
			s = "yes"
		}
	}()
	var a [3]int
	i := len(a)
	a[i] = 1
	return "no"
}

// The loop goes over a copy, and nothing else says what the elements are.
func copied() {
	a := [2]int{1, 2}
	for _, v := range a {
		println(v)
		a[1] = 9
	}
}

func pair() (int, int)             { return 2, 1 }
func appended() ([]int, int)       { return []int{5}, 6 }
func lookedUp() (map[int]int, int) { return map[int]int{1: 1, 2: 2}, 2 }

func spreads() {
	println(min(pair()), max(pair()), int(real(complex(func() (float64, float64) { return 1, 2 }()))))
	s := append(appended())
	println(len(s), s[1])
	delete(lookedUp())
}

func once() {
	number := func() complex128 { println("number"); return 0 }
	println(number() == 0)
	bytes := func() []byte { println("bytes"); return []byte("A") }
	println(unsafe.String(unsafe.SliceData(bytes()), len(bytes())))
}

func falls() {
	x := 1
	switch {
	case x == 1:
		x := 2
		println(x)
		fallthrough
	default:
		println(x)
	}
}

func main() {
	spreads()
	once()
	falls()
	copied()
	S(1).Caller()
	literalsInLoops()
	pointerRange()
	empty()
	shifts()
	println(outside())
}
