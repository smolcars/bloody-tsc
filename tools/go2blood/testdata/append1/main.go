package main

var x int

func change() int { x = 10; return 2 }
func main() {
	a := append([]int(nil), 1)
	a = a[:cap(a)]
	b := append(a, 2)
	b[0] = 9
	println(a[0])
	c := []int{1, 2}
	d := append(c[:1], 3, 4)
	println(c[1], d[1])
	e := []int{1, 2, 3}
	f := append(e[:1], e[2], e[1])
	println(f[1], f[2])
	i := 0
	i, e[i] = 1, 7
	println(i, e[0], e[1])
	x = 3
	x += change()
	println(x)
	v := int64(1<<32 + 65)
	println(string(v))
}
