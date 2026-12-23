// Command frames has values that Go keeps on the stack, and some that only look like it.
package main

var log []int

func use(xs ...int)    { log = append(log, xs...) }
func useSlice(x []int) { log = append(log, x...) }
func usePtr(p *int)    { log = append(log, *p) }
func seq(yield func(int) bool) {
	_ = yield(10) && yield(20)
}

// clobber writes over the frame of a function that is done.
func clobber(a, b, c, d int) int {
	xs := []int{a, b, c, d, a, b, c, d}
	return xs[0] + xs[1] + xs[2] + xs[3]
}

// Go makes the operands of a deferred call in the function that it wraps the call with.
func inLoop() {
	for i := range 3 {
		defer use(i, i+100)
		defer useSlice([]int{i, i + 200})
		defer usePtr(new(i + 300))
	}
}

func inRangeFunc() {
	for x := range seq {
		defer use(x, x+1)
		defer useSlice([]int{x, x + 2})
		defer usePtr(&[]int{x + 3}[0])
	}
	clobber(999, 998, 997, 996)
}

func deferred() {
	defer use(1, 2)
	defer func(xs ...int) { use(xs...); clobber(9, 9, 9, 9) }(3, 4)
	clobber(5, 6, 7, 8)
}

var gate, done = make(chan bool), make(chan bool)

func worker(xs ...int)   { <-gate; log = append(log, xs...); done <- true }
func structs(x [1][]int) { <-gate; log = append(log, x[0]...); done <- true }

func start(a, b int) {
	go worker(a, b)
	go structs([1][]int{{a + 1, b + 1}})
	go worker(append([]int{a}, b)...)
}

func show(what string) {
	print(what)
	for _, x := range log {
		print(" ", x)
	}
	println()
	log = nil
}

// Each turn of a loop has its own.
func all(y func(int) bool) { _ = y(1) && y(2) }
func keeps(n int) []int {
	s := make([]int, 0, 4)
	for i := range n {
		s = append(s, i+n)
	}
	return s
}
func each() {
	for x := range all {
		defer print(x, " ")
		defer func() { print(x, " ") }()
		defer usePtr(&x)
	}
	for i := 0; i < 2; i++ {
		defer func() { print(i, " ") }()
	}
}

func main() {
	inLoop()
	show("loop")
	inRangeFunc()
	show("range")
	deferred()
	show("deferred")
	start(42, 43)
	clobber(777, 778, 779, 780)
	sum := 0
	for range 3 {
		gate <- true
		<-done
	}
	for _, x := range log {
		sum += x
	}
	log = nil
	println("go", sum)
	a, b := keeps(1), keeps(2)
	println(a[0], b[0], b[1])
	each()
	show("each")
}
