package main

import "os"

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type Greeter interface {
	Greet() string
}

type Impl struct{ name string }

func (i Impl) Greet() string { return "hi:" + i.name }

func main() {
	// Zero-value anonymous struct embedding Impl: no expression of type Impl!
	var s struct{ Impl }
	var g Greeter = s
	out("anon_zero=" + g.Greet())
}
