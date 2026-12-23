// Command recover3 ends with a panic that nobody recovers: the deferred calls still run.
package main

// Nobody else calls Error. It runs when it is clear that nobody recovers, after the deferred calls.
type code int

func (c code) Error() string { println("asked", int(c)); return "the code" }

func say(s string) { println(s) }

func inner() {
	defer say("inner")
	panic("first")
}

func main() {
	func() {
		defer func() { recover() }()
		panic(code(1))
	}()
	defer say("main")
	defer func() {
		defer say("in a deferred call")
		panic("second")
	}()
	func() {
		defer func() { println(recover().(string)); panic(code(2)) }()
		inner()
	}()
}
