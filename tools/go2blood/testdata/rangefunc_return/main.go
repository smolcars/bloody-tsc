// Command rangefunc_return returns out of loops over functions, in functions with named results.
package main

func once(yield func(int) bool) { yield(1) }

func bare() (r int) {
	r = 42
	for range once {
		return
	}
	return 99
}

func deferred() (r int) {
	defer func() { r++ }()
	for range once {
		r = 4
		return
	}
	return 0
}

func seen() (r int) {
	seq := func(yield func() bool) {
		yield()
		println("result is", r)
		r++
	}
	for range seq {
		return 4
	}
	return 0
}

func nested(early bool) (n int, s string) {
	defer func() { s += "!" }()
	for range once {
		n = 1
		for i := range once {
			if early {
				return
			}
			n, s := i+7, "hidden"
			if n > 0 {
				return n, s + "."
			}
		}
	}
	return 3, "end"
}

func pair() (int, string) { return 5, "pair" }

func many() (n int, s any) {
	for range once {
		return pair()
	}
	return
}

func unnamed(stop bool) (int, any) {
	for range once {
		for i := range once {
			if stop {
				return pair()
			}
			return i, i
		}
	}
	return 0, nil
}

func swap() (a, b int) {
	a, b = 1, 2
	for range once {
		return b, a
	}
	return
}

func catching() (r int) {
	defer func() { recover(); r *= 2 }()
	for range once {
		return 21
	}
	return 0
}

func literal() int {
	f := func() (n int) {
		for n = range once {
			return
		}
		return 7
	}
	return f()
}

func nothing() {
	for range once {
		println("nothing")
		return
	}
	println("not here")
}

func main() {
	println(bare(), deferred(), seen())
	println(nested(true))
	println(nested(false))
	n, s := many()
	println(n, s.(string))
	n, s = unnamed(true)
	println(n, s.(string))
	n, s = unnamed(false)
	println(n, s.(int))
	println(swap())
	println(catching(), literal())
	nothing()
}
