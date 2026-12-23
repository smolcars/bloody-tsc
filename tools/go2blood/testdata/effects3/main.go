// Command effects3 ends before main: a package variable that nobody reads divides by zero.
package main

var zero int
var _ = 1 / zero

func main() { println("main") }
