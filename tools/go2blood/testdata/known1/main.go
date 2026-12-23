// Small functions that take functions: a call that says which ones may get a copy of its own.
package main

func one() int { return 1 }
func two() int { return 2 }

func pair(f, g func() int) int { return 10*f() + g() }

func inLiteral(f func() int) int {
	func() { f = two }()
	return f()
}

func inRange(f func() int) int {
	for _, f = range []func() int{two} {
	}
	return f()
}

func throughPointer(f func() int) int {
	p := &f
	*p = two
	return f()
}

func inBranch(f func() int, change bool) int {
	if change {
		f = two
	}
	return f()
}

func captured(f func() int) int {
	g := func() int { return 10 * f() }
	return g() + f()
}

func main() {
	// Which function stands at which place matters.
	println(pair(one, two), pair(two, one), pair(one, one), pair(two, two))
	other := two
	println(pair(one, other), pair(other, one))
	// The parameter gets another value, so a copy can't call the function that it was made for.
	println(inLiteral(one), inRange(one), throughPointer(one), inBranch(one, true), inBranch(one, false), captured(one))
}
