// Command problems has what cannot be translated: each place must be reported, never translated wrongly.
package main

type guard interface{ end() }

type one struct{}

func (one) end() { recover() }

func named() { recover() }

func each(yield func(int) bool) { yield(1) }

func crossing(n int) {
	if n == 0 {
		goto A
	}
	if n == 1 { // PROBLEM gotos that cross in crossing
		goto B
	}
A:
	println(1)
B:
	println(2)
}

var handlers = map[string]func(){"named": named} // PROBLEM a function that recovers is used as a value

func values() {
	defer handlers["named"]()
	f := func() { recover() } // PROBLEM a function that recovers is used as a value
	defer f()
	g := named // PROBLEM a function that recovers is used as a value
	defer g()
	h := one{}.end // PROBLEM a function that recovers is used as a value
	defer h()
	i := one.end // PROBLEM a function that recovers is used as a value
	defer i(one{})
	var x guard = one{}
	defer x.end() // PROBLEM defer of a method of an interface, and cmd/problems.(one).end recovers
}

func inLoop() {
	for range each {
		recover() // PROBLEM recover in a loop over a function
	}
}

func main() {
	crossing(1)
	defer recover() // PROBLEM defer recover()
	values()
	inLoop()
	println(1.5) // PROBLEM print of float64
}
