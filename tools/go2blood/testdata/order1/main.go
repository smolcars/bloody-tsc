package main

var n int

func arr() [2]int  { n++; return [2]int{1, 2} }
func k(i int) int  { n = n*10 + i; return n }
func r() (out int) { f := func() { out++ }; defer f(); return 3 }
func main() {
	println(len(arr()))
	println(n)
	for range arr() {
	}
	println(n)
	n = 0
	a := []int{1: k(1), 0: k(2)}
	println(n, a[0], a[1])
	println(r())
}
