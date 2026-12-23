// Addresses that no pointer can hold, in reflection; and one value at two types in unique.
package main

import (
	"fmt"
	"reflect"
	"unique"
)

func main() {
	s := []int32{10, 20, 30}
	p0 := reflect.ValueOf(s).Index(0).Addr()
	p1 := reflect.ValueOf(s).Index(1).Addr()
	p2 := reflect.ValueOf(s).Index(2).Addr()
	fmt.Println(p1.IsZero(), p1.IsNil(), p1.Equal(p1), p0.Equal(p1), p1.Equal(p0), p1.Pointer()-p0.Pointer())
	fmt.Println(*(*int32)(p0.UnsafePointer()), *(*int32)(p2.UnsafePointer()), p1.Elem().Int())
	var none *int32
	fmt.Println(reflect.ValueOf(none).IsZero(), reflect.ValueOf(none).Equal(p0))

	a, b, c := unique.Make[int](42), unique.Make[any](42), unique.Make[any](int8(42))
	fmt.Println(a.Value(), b.Value(), c.Value(), b == c, b == unique.Make[any](42), a == unique.Make(42))
	fmt.Println(unique.Make("x") == unique.Make("x"), unique.Make("x") == unique.Make("y"), unique.Make[any](nil).Value() == nil)
}
