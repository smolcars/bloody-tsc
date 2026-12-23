// Command recover2 checks which deferred calls run after a panic, and which of them can recover.
package main

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"
)

// state is what the functions between a panic and its recover put back.
var state int

func say(s string, n int) { println(s, n) }

func deep(n int) {
	defer func(old int) { state = old }(state)
	state++
	if n == 0 {
		panic("deep")
	}
	defer say("deep", n)
	if n%2 == 1 {
		defer say("odd", n)
	}
	for i := range 2 {
		defer say("loop", i)
	}
	deep(n - 1)
}

func numbers(yield func(int) bool) {
	defer say("end of numbers", 0)
	for i := range 3 {
		if !yield(i) {
			return
		}
	}
}

func overFunc() {
	defer say("first of overFunc", 0)
	for i := range numbers {
		defer say("overFunc", i)
		if i == 1 {
			panic("in the loop")
		}
	}
}

func between() {
	defer func() { println("recovered", recover().(string), state) }()
	deep(3)
}

func betweenLoop() {
	defer func() { println("recovered", recover().(string)) }()
	overFunc()
}

// The catching function has a loop over a function that defers calls itself.
func catchingLoop(fail bool) (r int) {
	defer func() { println("recovered", recover() != nil); r++ }()
	for i := range numbers {
		defer say("catchingLoop", i)
		if i == 1 {
			if fail {
				panic("x")
			}
			return 5
		}
	}
	return 9
}

var mu sync.Mutex

func locked() {
	mu.Lock()
	defer mu.Unlock()
	var list []int
	_ = list[state+4]
}

func again() {
	defer func() { println("last", recover().(string)) }()
	func() {
		defer say("between", 1)
		defer func() { defer say("in a deferred call", 2); panic("second") }()
		defer say("between", 3)
		panic("first")
	}()
}

func helper() bool { return recover() != nil }

func named() { println("named", helper(), recover() != nil) }

func indirect() {
	defer func() { println("then", recover() != nil) }()
	defer func() { println("helper", helper()) }()
	defer func() { func() { println("literal", recover() != nil) }() }()
	panic(1)
}

func direct() {
	defer func() { println("then", recover() != nil) }()
	defer named()
	panic(1)
}

type guard struct{ name string }

func (g *guard) end()  { println(g.name, recover() != nil) }
func (g guard) value() { println("value", g.name, recover() != nil) }

func others() {
	func() {
		g := &guard{"pointer"}
		defer g.end()
		panic(1)
	}()
	func() {
		for range 1 {
			defer named()
		}
		panic(1)
	}()
	func() {
		defer func(s string) bool { println(s, recover() != nil); return true }("with a parameter")
		panic(1)
	}()
	defer guard{"receiver"}.value()
	panic(1)
}

func generic[T any](out *T) {
	if r, ok := recover().(T); ok {
		*out = r
	}
}

func generics() (n int) {
	func() {
		defer generic(&n)
		panic(7)
	}()
	var s string
	func() {
		defer generic[string](&s)
		panic("text")
	}()
	println(s)
	return n
}

// Nothing panics here, although something does outside.
func noPanic() {
	defer func() { println("outside", recover() != nil) }()
	defer func() {
		defer func() { println("inside", recover() != nil) }()
	}()
	panic(1)
}

func init() {
	defer func() { println("init", recover() != nil) }()
	panic("init")
}

func init() {
	defer say("an init without recover", 0)
}

type S string

type code int

func kind(f func()) (s string) {
	defer func() {
		switch r := recover().(type) {
		case *runtime.PanicNilError:
			s = "nil: " + r.Error()
		case runtime.Error:
			s = "runtime: " + r.Error()
		case error:
			s = "error: " + r.Error()
		case S:
			s = "S: " + string(r)
		case string:
			s = "string: " + r
		case code:
			s = "code"
		}
	}()
	f()
	return "none"
}

func kinds() {
	zero := 0
	var c chan int
	var none error
	var noBytes []byte
	short := []int{1}
	for _, f := range []func(){
		func() {},
		func() { panic(S("a")) },
		func() { panic("runtime error: not really") },
		func() { panic(nil) },
		func() { panic(none) },
		func() { defer panic(nil) },
		func() { defer none.Error(); println("not here") },
		func() { println(1/zero, func() int { println("before the division"); return 1 }()) },
		func() { _ = unsafe.String(&noBytes[0], len(noBytes)) },
		func() { _ = none.(error) },
		func() { _ = none.(any) },
		func() { panic(errors.New("e")) },
		func() { panic(code(3)) },
		func() { zero = 1 / zero },
		func() { _ = [2]int(short) },
		func() { close(c) },
		func() { c = make(chan int); close(c); close(c) },
		func() { var m map[int]int; m[1] = 2 },
	} {
		println(kind(f))
	}
}

func builtins() {
	m := map[int]int{1: 1, 2: 2}
	a := []int{1, 2, 3}
	func() {
		defer func() { println(recover().(string)) }()
		defer panic("deferred panic")
		k := 1
		defer delete(m, k)
		defer println("deferred println", k, len(m))
		defer print("deferred ", "print\n")
		defer copy(a, a[1:])
		defer clear(a[2:])
		k = 2
	}()
	println(len(m), a[0], a[1], a[2])
}

func main() {
	between()
	betweenLoop()
	println(catchingLoop(false))
	println(catchingLoop(true))
	println(kind(locked))
	mu.Lock()
	mu.Unlock()
	again()
	indirect()
	direct()
	others()
	println(generics())
	noPanic()
	kinds()
	builtins()
}
