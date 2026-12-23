// Slices as arrays, and the fields of a struct by reflection.
package main

import (
	"fmt"
	"reflect"
)

type point struct {
	X, Y int
	name string
}

func main() {
	s := []byte{1, 2, 3, 4, 5}
	a := [4]byte(s)
	s[0] = 9
	fmt.Println(a, [0]byte(s), [2]string([]string{"a", "b", "c"}))
	p := (*[2]int)([]int{1, 2, 3})
	p[1] = 7
	fmt.Println(*p)
	for f, v := range reflect.ValueOf(point{1, 2, "p"}).Fields() {
		fmt.Println(f.Name, f.Type, v)
	}
	fmt.Println([8]byte(s))
}
