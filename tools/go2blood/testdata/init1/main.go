package main

var count int

func bump(n int) int { count += n; return n }

var _ = bump(1)
var unused = bump(2)
var used = bump(4)

func init() { count += 8 }
func main() { println(count, used) }
