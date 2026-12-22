package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// Non-crashing cases of pin() bug in parallel assignment
	i := 0
	a := []int{10, 20}
	i, a[i] = 1, 99
	out("idx: i=" + strconv.Itoa(i) + " a=" + strconv.Itoa(a[0]) + "," + strconv.Itoa(a[1]))

	s1 := []int{1}
	s2 := []int{2}
	s1, s1[0] = s2, 99
	out("slice_swap: s1[0]=" + strconv.Itoa(s1[0]) + " s2[0]=" + strconv.Itoa(s2[0]))

	m1 := map[string]int{"k": 1}
	m2 := map[string]int{"k": 2}
	m1, m1["k"] = m2, 99
	out("map_swap: m1[k]=" + strconv.Itoa(m1["k"]) + " m2[k]=" + strconv.Itoa(m2["k"]))
}
