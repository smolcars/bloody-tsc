package main

import "unsafe"

var x int

func change() int { x = 10; return 2 }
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
}
