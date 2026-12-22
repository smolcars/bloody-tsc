package main

type T struct {
	A int
	B string
}

func (t T) Val() int { return t.A }

type U struct{ T }
type I interface{ Val() int }

func inc() (n int) { defer func() { n++ }(); return 4 }
func main() {
	z := 0.0
	nan := z / z
	m := map[float64]int{nan: 3}
	m[nan] = 4
	println(len(m), m[nan], min(nan, z) != z)
	q := map[T]int{}
	for i := range 256 {
		q[T{i, "a"}] = i
	}
	n := 0
	for k, v := range q {
		if k.A == v {
			n++
		}
		delete(q, k)
	}
	println(n, len(q))
	a := [3]int{1, 2, 3}
	n = 0
	for _, v := range a {
		a[1] = 20
		n += v
	}
	println(n)
	n = 0
	for _, v := range a[:] {
		a[1] = 10
		n += v
	}
	println(n)
	f := []func() int{}
	for i := 0; i < 3; i++ {
		f = append(f, func() int { return i })
	}
	println(f[0](), f[1](), f[2](), inc())
	t := U{T{1, "a"}}
	var ii I = t
	fn := t.Val
	t.A = 5
	println(ii.Val(), fn(), t.Val())
	s := "x\xe0\x80\x80\xf4\x90\x80\x80"
	n = 0
	for _, r := range s {
		if r == 0xfffd {
			n++
		}
	}
	println(n)
	x, y := int8(-128), int8(-1)
	k := uint(80)
	println(x/y, x%y, x>>k, x<<k)
}
