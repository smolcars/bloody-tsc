package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type node struct {
	v    int
	next *node
}

func main() {
	// 1. i, a[i] = 1, 99
	i := 0
	a := []int{10, 20}
	i, a[i] = 1, 99
	out("idx: i=" + strconv.Itoa(i) + " a=" + strconv.Itoa(a[0]) + "," + strconv.Itoa(a[1]))

	// 2. p, p.next = p.next, prev (linked list reversal)
	n2 := &node{v: 2}
	n1 := &node{v: 1, next: n2}
	var prev *node
	p := n1
	for p != nil {
		p, p.next, prev = p.next, prev, p
	}
	out("rev: prev=" + strconv.Itoa(prev.v) + " next=" + strconv.Itoa(prev.next.v) + " end=" + strconv.FormatBool(prev.next.next == nil))

	// 3. s1, s1[0] = s2, 99
	s1 := []int{1}
	s2 := []int{2}
	s1, s1[0] = s2, 99
	out("slice_swap: s1[0]=" + strconv.Itoa(s1[0]) + " s2[0]=" + strconv.Itoa(s2[0]))
}
