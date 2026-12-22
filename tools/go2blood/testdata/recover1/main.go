// Command recover1 panics and recovers in many ways.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

func catch(f func()) (got any) {
	defer func() { got = recover() }()
	f()
	return "no panic"
}

func unnamed(n int) string {
	defer func() { line("in unnamed: %v", recover()) }()
	if n > 2 {
		panic(n)
	}
	return strings.Repeat("x", n)
}

func order(name string, fail bool) (n int, err error) {
	defer line("first defer of %s", name)
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s: %v", name, r)
			n *= 2
		}
	}()
	for i := range 3 {
		defer line("defer %d, n is %d", i, n)
		n += i
	}
	if fail {
		panic(errors.New("failed"))
	}
	return n + 100, nil
}

type stack struct{ log []string }

func (s *stack) guard(name string) {
	if r := recover(); r != nil {
		s.log = append(s.log, fmt.Sprintf("%s got %v", name, r))
	}
}

func (s *stack) run(name string, depth int) {
	defer s.guard(name)
	if depth == 0 {
		panic("bottom")
	}
	s.run(fmt.Sprint(name, depth), depth-1)
	panic("after " + name)
}

func again() (r any) {
	defer func() { r = recover() }()
	defer func() { panic(fmt.Sprint("second, after ", recover())) }()
	panic("first")
}

func passOn() (text string) {
	defer func() { text = fmt.Sprint("outer ", recover()) }()
	func() {
		// A deferred call here would not run in the translation: this function does not recover.
		catch(func() {})
		panic("through")
	}()
	return "not here"
}

type custom struct{ A, B int }

func main() {
	line("%v", catch(func() {}))
	line("%v", catch(func() { panic("text") }))
	line("%q", catch(func() { panic(fmt.Sprintf("%d", 5)) }))
	line("%v", catch(func() { panic(custom{1, 2}) }) == any(custom{1, 2}))
	line("%+v", catch(func() { panic(&custom{3, 4}) }))
	err := errors.New("an error")
	line("%v", catch(func() { panic(err) }) == any(err))
	var list []int
	index := 5
	line("%v", catch(func() { list[index]++ }))
	var i any = "s"
	line("%v", catch(func() { line("%d", i.(int)) }) != nil)
	line("%q %q", unnamed(2), unnamed(3))
	for _, fail := range []bool{false, true} {
		n, err := order("order", fail)
		line("%d %v", n, err)
	}
	s := &stack{}
	s.run("a", 3)
	line("%s", strings.Join(s.log, "\n"))
	line("%v", again())
	line("%v", passOn())
	total := 0
	for i := range 2000 {
		if catch(func() {
			if i%2 == 0 {
				panic(i)
			}
		}) == any(i) {
			total++
		}
	}
	line("%d recovered, and now %v", total, recover())
}

func line(format string, args ...any) { write(append(fmt.Appendf(nil, format, args...), '\n')) }

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }
