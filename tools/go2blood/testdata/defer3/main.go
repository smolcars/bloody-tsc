package main

type T struct{ n int }

func (t T) show() { println(t.n) }
func p(n int)     { println(n) }
func seq(yield func(int) bool) {
	if yield(4) {
		yield(5)
	}
}
func a(b bool) {
	defer p(1)
	if b {
		defer p(2)
	}
	defer p(3)
}
func d() { v := &T{6}; defer v.show(); v.n = 7 }
func f() {
	for i := range seq {
		defer p(i)
	}
	println(8)
}
func g()    { t := []T{{9}}; defer t[0].show(); t[0].n = 10 }
func main() { a(true); d(); f(); g() }
