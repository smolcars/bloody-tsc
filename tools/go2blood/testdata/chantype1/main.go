package main

func main() {
	var a, b [2]int
	println(any(a) == any(b))
	c := make(chan int)
	var r <-chan int = c
	var s chan<- int = c
	_, ok := any(r).(chan int)
	println(ok, any(r) == any(s), any(c) == any(s))
	switch any(r).(type) {
	case chan int:
		println("both")
	case <-chan int:
		println("recv")
	}
}
