package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type box struct{ x int }

func (b box) show(tag string) {
	out(tag + "=" + strconv.Itoa(b.x))
}

var gbox = box{x: 1}

func testDeferValRecv() {
	// 1a. Global struct with value receiver
	defer gbox.show("global_val")
	gbox.x = 2

	// 1b. Pointer to struct with value receiver
	p := &box{x: 10}
	defer p.show("ptr_val")
	p.x = 20

	// 1c. Local boxed struct with value receiver
	loc := box{x: 100}
	lp := &loc
	defer loc.show("local_boxed_val")
	lp.x = 200
}

func testDeferOrder() {
	defer out("order:1")
	if true {
		defer out("order:2")
	}
	defer out("order:3")
}

func setInt(p *int) { *p = 42 }

func testNamedClosure() (r int) {
	fn := func() { r = 42 }
	defer fn()
	return 1
}

func testNamedPtr() (r int) {
	p := &r
	defer setInt(p)
	return 1
}

func main() {
	testDeferValRecv()
	testDeferOrder()
	out("named_closure=" + strconv.Itoa(testNamedClosure()))
	out("named_ptr=" + strconv.Itoa(testNamedPtr()))
}
