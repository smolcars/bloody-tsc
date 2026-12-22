// Deferred calls in all the places where they are registered differently.
package main

import (
	"errors"
	"sync"
)

func seq(n int) func(func(int) bool) {
	return func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				println("stopped at", i)
				return
			}
		}
	}
}

func say(s string, n int) { println(s, n) }

// A return out of a loop over a function, whose result a deferred call changes.
func find(want int) (got int, err error) {
	defer func() {
		if err != nil {
			got = -1
		}
		got *= 10
	}()
	for i := range seq(5) {
		defer say("saw", i)
		if i == want {
			return i, nil
		}
		for k := range seq(3) {
			defer say("inner", k)
			if i == 1 && want == 9 {
				return k, errors.New("inner")
			}
		}
	}
	return 7, errors.New("missing")
}

type lock struct {
	name string
	mu   *sync.Mutex
}

func (l lock) unlock()  { println("unlock", l.name); l.mu.Unlock() }
func (l *lock) rename() { println("rename", l.name) }

type owner struct {
	lock
	other *lock
}

func nested(a, b bool) {
	mu := &sync.Mutex{}
	o := owner{lock{"first", mu}, &lock{"second", mu}}
	defer say("outer", 1)
	mu.Lock()
	defer o.unlock()
	defer o.rename()
	if a {
		defer o.other.rename()
		if b {
			o.other = &lock{"third", mu}
			defer o.other.rename()
			defer say("deep", 2)
		} else {
			defer say("else", 3)
			return
		}
	}
	switch {
	case b:
		defer say("case", 4)
	}
	o.lock.name = "changed"
	defer say("last", 5)
}

func jumps() {
	i := 0
again:
	defer say("goto", i)
	i++
	if i < 3 {
		goto again
	}
}

func captured() (n int) {
	add := func() { n++ }
	for range 3 {
		defer add()
	}
	if n == 0 {
		return 10
	}
	return 20
}

func order() {
	x := 1
	get := func() int { x *= 2; return x }
	s := []int{0, 0, 0, 0, 0, 0, 0, 0, 0}
	s[x] += get()
	x += get()
	s[x], x = get(), 3
	println(x, s[1], s[2], s[6], s[8])
	t := append(s[:1], s[1], get(), s[2])
	println(len(t), t[1], t[2], t[3])
}

func main() {
	for _, want := range []int{0, 2, 9, 8} {
		n, err := find(want)
		println(n, err != nil)
	}
	nested(false, false)
	nested(false, true)
	nested(true, false)
	nested(true, true)
	jumps()
	println(captured())
	order()
}
