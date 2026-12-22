package main

func seq(yield func(int) bool) {
	for i := range 5 {
		if !yield(i) {
			break
		}
	}
}
func pick() int {
	for n := range seq {
		if n == 3 {
			return n
		}
	}
	return 99
}
func main() {
	n := 0
Outer:
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if j == 2 {
				continue Outer
			}
			n++
		}
	}
	println(n, pick())
	k := 0
Again:
	k++
	if k < 3 {
		goto Again
	}
	if k == 3 {
		goto Out
	}
	k = 93
Out:
	println(k)
	s := []int{1, 2, 3, 4}
	copy(s[1:], s[:3])
	t := append(s[:2:2], 8)
	println(s[1], s[2], s[3], t[2])
	m := map[[2]int]int{}
	var key [2]int
	key[0] = 1
	m[key] = 7
	println(m[key])
	var i any = "a"
	switch v := i.(type) {
	case string:
		println(v)
	default:
		println("no")
	}
}
