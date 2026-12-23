// Command byname1 finds methods by names that only the running program knows, also those of embedded fields.
package main

import "reflect"

type A struct{ n int }

func (a A) Show()   { println("show", a.n) }
func (a *A) Set()   { a.n++; println("set", a.n) }
func (A) Twice()    { println("twice of A") }
func (A) Other()    { println("other of A") }
func (A) Shadowed() { println("shadowed") }

type c struct{}

func (c) Twice() { println("twice of c") }
func (c) Deep()  { println("deep") }

type B struct {
	A
	*c
}

func (B) Own()   { println("own") }
func (B) Other() { println("other of B") }

type D struct {
	B
	Shadowed int
}

func try(x any, names ...string) {
	for _, name := range names {
		m := reflect.ValueOf(x).MethodByName(name)
		println(name, m.IsValid())
		if m.IsValid() {
			m.Call(nil)
		}
	}
}

func main() {
	b := B{A{1}, &c{}}
	names := []string{"Own", "Other", "Show", "Set", "Twice", "Deep", "Shadowed", "None"}
	try(b, names...)
	try(&b, names...)
	try(&D{B: b}, names...)
	find := reflect.ValueOf(&b).MethodByName
	find("Set").Call(nil)
	println(b.n)
}
