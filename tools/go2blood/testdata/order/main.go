package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type S struct{ n int }

var sideCount int

func makeArr() [3]int {
	sideCount++
	return [3]int{1, 2, 3}
}

func main() {
	// 1. p.n += f() where f mutates p.n
	p := &S{n: 10}
	f := func() int { p.n = 100; return 5 }
	p.n += f()
	out("compound_field=" + strconv.Itoa(p.n))

	// 2. a[i], _ = pair() where pair mutates i
	i := 0
	a := []int{1, 2}
	pair := func() (int, int) { i = 1; return 10, 20 }
	a[i], _ = pair()
	out("multi_ret_idx: a=" + strconv.Itoa(a[0]) + "," + strconv.Itoa(a[1]))

	// 3. fn(mutateFn()) where fn is a func var
	var fn func(int) int
	fn = func(x int) int { return x + 1 }
	mutFn := func() int {
		fn = func(x int) int { return x + 100 }
		return 5
	}
	out("fn_var=" + strconv.Itoa(fn(mutFn())))

	// 4. len(makeArr()) must call makeArr()
	n := len(makeArr())
	out("len_call: n=" + strconv.Itoa(n) + " sideCount=" + strconv.Itoa(sideCount))
}
