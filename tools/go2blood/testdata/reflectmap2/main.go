// A map type that only a function's signature mentions, in a program that never uses a map: keys of such
// arrays have no hash in the runtime.
package main

import "reflect"

func main() {
	var f func(map[[3]byte]int)
	println(reflect.TypeOf(f).In(0).Key().Len())
}
