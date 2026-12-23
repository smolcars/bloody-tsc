// Command order2 checks when the parts of a statement are read: Go does calls, len, slicing and some more from
// left to right, and all else at the end.
package main

import (
	"fmt"
	"unsafe"
)

var x int

func change() int { x = 10; return 2 }

type T struct{ x, y int }

type P struct {
	a, b bool
	n    int
	s    []int
	m    map[string]int
	i    any
	t    T
	str  string
	c    chan bool
}

func fresh() *P {
	c := make(chan bool, 2)
	c <- true
	c <- false
	return &P{true, true, 1, []int{1, 2}, map[string]int{"k": 1}, 3, T{1, 2}, "old", c}
}

func (p *P) hit() int {
	p.a, p.n, p.i, p.t.x, p.str = false, 9, 5, 6, "new"
	p.s = append(p.s, 5)
	p.s[0] = 7
	p.m["k"] = 8
	return 1
}

func (p *P) yes() bool { return p.hit() == 1 }

func ints(a, b int)       { println(a, b) }
func bools(a bool, b int) { println(a, b) }
func two(a, b any)        { fmt.Println(a, b) }

func numbers() {
	p := fresh()
	ints(p.n, p.hit())
	p = fresh()
	ints(len(p.s), p.hit())
	p = fresh()
	ints(p.s[0], p.hit())
	p = fresh()
	ints(p.m["k"], p.hit())
	p = fresh()
	ints(p.i.(int), p.hit())
	p = fresh()
	ints(len(p.s[0:]), p.hit())
	p = fresh()
	ints(min(p.n, 3), p.hit())
	p = fresh()
	println(p.n + p.hit())
	p = fresh()
	println(len(p.s) + p.hit())
}

func conditions() {
	p := fresh()
	bools(p.a && p.b, p.hit())
	p = fresh()
	bools(!p.a || p.b && p.a, p.hit())
	p = fresh()
	bools(p.t == T{1, 2}, p.hit())
	p = fresh()
	println(p.n, true && p.yes() && true)
	p = fresh()
	println(p.a, true && <-p.c, <-p.c)
}

func interfaces() {
	p := fresh()
	two(p.n, p.hit())
	p = fresh()
	two(p.s, p.hit())
	p = fresh()
	two(p.s[0:], p.hit())
	p = fresh()
	two(p.t, p.hit())
	p = fresh()
	two(p.str+"x", p.hit())
	p = fresh()
	two([]byte(p.str), p.hit())
	p = fresh()
	two(string([]byte(p.str)), p.hit())
	p = fresh()
	two(cap(p.s) > 2, p.hit())
	p = fresh()
	two(*new(p.n), p.hit())
	p = fresh()
	two(T{p.n, 3}, p.hit())
	p = fresh()
	two([]int{p.n, 3}, p.hit())
	p = fresh()
	two(&T{p.n, 3}, p.hit())
	p = fresh()
	two(map[string]int{"z": p.n}, p.hit())
}

type num int

func (n num) show(int)       { println(int(n)) }
func (n *num) set(v int) int { *n = num(v); return v }

type outer struct{ num }

func receivers() {
	n := new(num)
	n.show(n.set(2))
	o := &outer{}
	o.show(o.set(3))
	defer o.show(o.set(4))
	defer n.show(n.set(5))
}

func values() {
	x := 1
	{
		var x, y = 2, x
		println(x, y)
	}
	println(x)
}

func main() {
	s := []int{0, 0}
	i := 0
	i, s[i] = 1, 7
	println(i, s[0], s[1])
	x = 3
	x += change()
	println(x)
	str := "abcd"
	part := unsafe.Slice(unsafe.StringData(str), 2)
	println(len(part), cap(part))
	a := []int{3}
	b := []int{9}
	println(a[0], copy(a, b))
	numbers()
	conditions()
	interfaces()
	receivers()
	values()
}
