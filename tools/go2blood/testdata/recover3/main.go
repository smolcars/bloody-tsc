// Command recover3 ends with a panic that nobody recovers: the deferred calls still run.
package main

func say(s string) { println(s) }

func inner() {
	defer say("inner")
	panic("first")
}

func main() {
	func() {
		defer func() { recover() }()
		panic("recovered")
	}()
	defer say("main")
	defer func() {
		defer say("in a deferred call")
		panic("second")
	}()
	func() {
		defer func() { println(recover().(string)); panic("again") }()
		inner()
	}()
}
