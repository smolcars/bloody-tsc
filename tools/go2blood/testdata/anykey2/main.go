// Values of all kinds in interfaces, compared and used as keys.
package main

import (
	"math"
	"sync"
)

type inner struct {
	s string
	f float64
	b bool
}

type key struct {
	a    int8
	b    uint16
	in   inner
	any  any
	arr  [3]int32
	p    *int
	_    int
	c    complex64
	f32  float32
	last byte
}

type named int

func main() {
	n := 5
	make1 := func(change int) key {
		k := key{a: 1, b: 2, in: inner{string([]byte("ab")), 0, true}, any: inner{"x", 1, false}, arr: [3]int32{1, 2, 3}, p: &n, c: 1 + 2i, f32: 1.5, last: 9}
		switch change {
		case 1:
			k.a = -1
		case 2:
			k.in.s = "ac"
		case 3:
			k.in.f = math.Copysign(0, -1)
		case 4:
			k.any = inner{"x", 2, false}
		case 5:
			k.any = named(5)
		case 6:
			k.arr[2] = 4
		case 7:
			k.p = new(int)
		case 8:
			k.c = 1 + 3i
		case 9:
			k.f32 = 2
		case 10:
			k.last = 8
		case 11:
			k.any = nil
		case 12:
			k.in.f = math.NaN()
		}
		return k
	}
	m := map[any]int{}
	var s sync.Map
	for i := range 13 {
		println(i, any(make1(0)) == any(make1(i)), any(make1(i)) == any(make1(i)))
		m[make1(i)]++
		m[make1(i)]++
		s.Store(make1(i), i)
	}
	println(len(m), m[make1(0)], m[make1(3)], m[make1(5)], m[make1(12)])
	v, ok := s.Load(make1(4))
	println(v.(int), ok)
	println(any([2]string{"a", "b"}) == any([2]string{"a", "b"}), any([2]string{"a", "b"}) == any([2]string{"a", "c"}))
	println(any([2]any{1, "b"}) == any([2]any{1, "b"}), any([2]any{1, "b"}) == any([2]any{int8(1), "b"}))
	println(any(struct{}{}) == any(struct{}{}), any(named(1)) == any(1), any([0]int{}) == any([0]int{}))
	m = map[any]int{struct{}{}: 1, [1]int{1}: 2, [1]int{2}: 3, 1: 4, "1": 5, 1.0: 6, named(1): 7}
	println(len(m), m[struct{}{}], m[[1]int{1}], m[[1]int{2}], m[1], m["1"], m[1.0], m[named(1)])
	sum := 0
	for k := range m {
		if a, ok := k.([1]int); ok {
			sum += a[0]
		}
	}
	println(sum)
}
