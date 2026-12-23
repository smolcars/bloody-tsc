// Command effects2 ends before main: a package variable that nobody reads panics.
package main

func bad() int { panic("bad") }

var _ = bad()

func main() { println("main") }
