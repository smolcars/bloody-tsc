package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type Greeter interface {
	Greet() string
}

type Impl struct{ name string }

func (i Impl) Greet() string { return "hi:" + i.name }

type Bar struct{ x int }

func (b *Bar) Baz() int { return b.x + 1 }

var Foo = &Bar{x: 41}

func main() {
	// 1. Anonymous struct embedding a named type implementing an interface
	var g Greeter = struct{ Impl }{Impl{"anon"}}
	out("anon_iface=" + g.Greet())

	// 2. Two capitals on static constant global pointer: Foo.Baz()
	out("two_caps=" + strconv.Itoa(Foo.Baz()))
}
