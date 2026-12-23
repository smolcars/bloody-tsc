// Command defer4 checks when the parts of a deferred call, and of a go statement, are computed.
package main

var n int

func show(x, y int) { println(x, y) }
func next() int     { n++; return n }

type num int

func (r num) show(y int) { println(int(r), y) }

func pair() (int, int) { println("pair"); return 3, 4 }

func function() func(int, int) {
	println("function")
	return func(a, b int) { println("called", a, b) }
}

type recv struct{}

func (recv) m(a, b int)       { println("method", a, b) }
func (recv) list(a ...int)    { println("list", len(a)) }
func receiver() recv          { println("receiver"); return recv{} }
func pointer() *recv          { println("pointer"); return &recv{} }
func table() map[string]*recv { println("table"); return map[string]*recv{"a": {}} }

func arguments() {
	defer show(n, next())
	x := num(1)
	set := func() int { x = 2; return 3 }
	defer x.show(set())
	p := new(num)
	defer p.show(func() int { *p = 7; return 8 }())
	defer func(a, b int) { println("literal", a, b) }(n, next())
	if n > 0 {
		defer show(n, next())
	}
	for range 2 {
		defer show(n, next())
	}
}

func spreads() {
	function()(pair())
	receiver().m(pair())
	pointer().list(pair())
	table()["a"].m(pair())
	defer function()(pair())
	defer receiver().m(pair())
	if n > 0 {
		defer pointer().list(pair())
		defer table()["a"].m(pair())
	}
	println("end")
}

func goroutines() {
	done := make(chan bool)
	n = 1
	go func(a, b int) { show(a, b); done <- true }(n, next())
	<-done
}

func main() {
	arguments()
	spreads()
	goroutines()
}
