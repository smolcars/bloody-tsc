// Command assign3 assigns to several places at once, where one place depends on another.
package main

type T struct{ x int }

type S struct {
	i int
	s []int
	p *T
	a [3]int
}

func two() (int, int) { return 1, 7 }

func say(s string, n int) int { println(s, n); return n }

func fields() {
	st, a := S{}, []int{10, 20}
	st.i, a[st.i] = 1, 99
	println(st.i, a[0], a[1])
	st, a = S{}, []int{10, 20}
	st, a[st.i] = S{i: 1}, 88
	println(st.i, a[0], a[1])
	old, other := []int{1, 2}, []int{3, 4}
	st = S{s: old}
	st.s, st.s[0] = other, 77
	println(old[0], other[0], st.s[0])
	t1, t2 := &T{1}, &T{2}
	st = S{p: t1}
	st.p, st.p.x = t2, 66
	println(t1.x, t2.x)
	m := map[int]int{}
	st = S{}
	st.i, m[st.i] = two()
	println(m[0], m[1])
	st.i, m[st.i] = 0, 9
	println(m[0], m[1])
	pt := &S{s: old}
	pt.i, pt.s[pt.i] = 1, 55
	println(old[0], old[1])
	pt, pt.i = &S{i: 5}, 6
	println(pt.i)
}

func arrays() {
	var a [3]int
	i := 0
	i, a[i] = 1, 55
	println(i, a[0], a[1])
	i, a[i] = two()
	println(i, a[0], a[1])
	var st S
	st.i, st.a[st.i] = 2, 5
	println(st.i, st.a[0], st.a[2])
	st.a[0], st.a[st.a[0]-3] = 1, 8
	println(st.a[0], st.a[1], st.a[2])
	var g [2][2]int
	g[0][0], g[g[0][0]][1] = 1, 9
	println(g[0][0], g[0][1], g[1][1])
	a[say("index", 1)], _ = say("value", 3), 4
	println(a[1])
	a[say("index", 2)] = say("value", 6)
	println(a[2])
	a[0], a[1] = a[1], a[0]
	println(a[0], a[1])
}

func compound() {
	var a [2]int
	a[0], a[1] = 9, 1
	a[say("index", 0)] /= say("value", 2)
	a[say("index", 1)] <<= say("value", 2)
	a[say("index", 1)] += say("value", 2)
	a[say("index", 1)]++
	println(a[0], a[1])
	b := [2]string{"a", "b"}
	b[say("index", 1)] += "c"
	println(b[0], b[1])
}

func ranges() {
	a := []int{1, 2}
	i := 1
	for i, a[i] = range []int{3} {
	}
	println(i, a[0], a[1])
	var st S
	st.i = 2
	for st.i, st.a[st.i] = range []int{4} {
	}
	println(st.i, st.a[0], st.a[2])
	i = 1
	for i, a[i] = range func(yield func(int, int) bool) { yield(0, 8) } {
	}
	println(i, a[0], a[1])
	i = 1
	for i, a[i] = range map[int]int{0: 6} {
	}
	println(i, a[0], a[1])
	c := make(chan int, 1)
	c <- 1
	ok := []bool{false, false}
	i = 0
	select {
	case i, ok[i] = <-c:
	}
	println(i, ok[0], ok[1])
}

func main() {
	fields()
	arrays()
	compound()
	ranges()
}
