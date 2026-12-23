// Command compare1 compares and hashes values that can't be compared, and some that can.
package main

type box struct{ x any }

type first struct {
	n int
	x any
}

type key struct {
	c complex128
	n int
}

type small struct {
	c complex64
	s string
}

func try(name string, f func() bool) {
	defer func() {
		if r := recover(); r != nil {
			println(name, "panics:", r.(error).Error())
		}
	}()
	println(name, f())
}

func text() [0]string { println("operand"); return [0]string{} }

func main() {
	list := []int{1}
	m := map[int]int{}
	f := func() {}
	for i, v := range []any{list, m, f, box{list}, box{m}, box{f}, box{box{list}}, [1]any{list}, first{1, list}, struct{ s []int }{list}} {
		println(i)
		same := v
		try("==", func() bool { return v == same })
		try("!=", func() bool { return v != same })
		try("nil", func() bool { return v == nil })
		try("other", func() bool { return v == any(1) })
		table := map[any]int{0: 0}
		try("read", func() bool { return table[v] == 0 })
		try("write", func() bool { table[v] = 1; return true })
		try("delete", func() bool { delete(table, v); return true })
		boxes := map[box]int{{1}: 1}
		try("box", func() bool { _, ok := boxes[box{v}]; return ok })
	}
	a, b := first{1, list}, first{2, list}
	try("first field differs", func() bool { return any(a) == any(b) })
	try("structs", func() bool { return a == b })
	b.n = 1
	try("structs", func() bool { return a == b })
	x := [2]any{1, list}
	y := x
	try("arrays", func() bool { return x == y })
	y[0] = 2
	try("arrays", func() bool { return x == y })
	try("arrays", func() bool { return x != y })
	try("in interfaces", func() bool { return any(x) == any(y) })
	try("no elements", func() bool { return text() == text() })
	try("no elements", func() bool { return text() != text() })
	try("switch", func() bool {
		switch any(list) {
		case any(m):
			return false
		}
		return true
	})
	keys := map[key]int{{1, 3}: 7}
	println(keys[key{1, 3}], keys[key{1 + 1i, 3}], keys[key{1, 4}])
	smalls := map[small]int{{2i, "a"}: 5}
	println(smalls[small{2i, "a"}], smalls[small{2, "a"}], smalls[small{2i, "b"}])
	numbers := map[complex128]int{1i: 1}
	println(numbers[1i], numbers[1])
	println(map[any]int{key{1, 2}: 4, 1i: 5}[key{1, 2}], any(1i) == any(1i), any(1i) == any(2i))
}
