// Command generic_local has types that are declared inside of generic functions.
package main

func number[T any]() any {
	type X int
	return X(0)
}

func inner[T any]() any {
	f := func() any {
		type Y struct{ n int }
		return Y{1}
	}
	return f()
}

type list[T any] struct{ items []T }

func (l list[T]) kind() any {
	type K string
	return K("k")
}

func both[A, B any](a A) (any, any) {
	type P struct{ a A }
	return P{a}, any(P{a}).(P)
}

func isNumber[T any](v any) bool {
	return v == number[T]()
}

func main() {
	println(number[int]() == number[int](), number[int]() == number[string]())
	println(inner[int]() == inner[int](), inner[int]() == inner[string]())
	println(list[int]{}.kind() == list[int]{}.kind(), list[int]{}.kind() == list[string]{}.kind())
	x, x2 := both[int, string](1)
	y, _ := both[int, bool](1)
	println(x == x2, x == y)
	println(isNumber[int](number[int]()), isNumber[int](number[bool]()))
}
