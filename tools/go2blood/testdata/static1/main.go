package main

type T struct {
	s string
	n int
}

func val() int { return 7 }

var x = T{"\xff", val()}
var y = []int{88, 88, 88}

func main() { println(len(x.s), x.s[0], x.n, y[0]) }
