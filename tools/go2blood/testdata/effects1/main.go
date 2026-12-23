// Command effects1 has package variables that nobody reads, whose values are computed with effects.
package main

import (
	"os"
	"path/filepath"
	"syscall"
)

type reg struct{ n int }

func (r *reg) add(v int) int          { r.n += v; return r.n }
func put(m map[string]int, v int) int { m["a"] = v; return v }
func set(x *int) int                  { *x = 3; return 1 }
func up(i int) int {
	if i > 0 {
		down()
	}
	n++
	return n
}
func down() int             { return up(0) }
func pass(x *int) int       { return set(x) }
func elem(s []int) *int     { return &s[0] }
func fresh() map[string]int { m := map[string]int{}; m["x"] = 1; return m }

var (
	n, k, q int
	r       reg
	m       = map[string]int{}
	s       = make([]int, 0, 1)
	t       = []int{0}
	last    int
)

var _ = r.add(10)
var _ = put(m, 42)
var unused = set(&k)
var _ = pass(&q)
var _ = append(s, 5)
var _ = set(elem(t))
var _ = up(0)
var _ = down()
var _ = fresh()

var dir, _ = os.MkdirTemp("", "effects1")
var marker = filepath.Join(dir, "sub")
var _ = syscall.Mkdir(marker, 0o755)

func bad() int { panic("bad") }

func looped() int {
	for last = range 3 {
	}
	return 0
}
func turns(yield func() bool) { println("turns", yield()) }
func over() int {
	for range turns {
	}
	return 1
}

var _ = looped()
var unread = over()

func main() {
	println(last)
	println(r.n, m["a"], k, q, s[:1][0], t[0], n)
	_, err := os.Stat(marker)
	println(err == nil)
	os.RemoveAll(dir)
	println(len(os.Args) > 5 && bad() == 1)
}
