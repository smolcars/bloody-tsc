// reflect on maps whose entries have all kinds of sizes and gaps.
package main

import (
	"fmt"
	"math"
	"reflect"
	"sort"
)

type pair struct {
	a int8
	b string
}

type wide struct {
	a int8
	b float64
	c [3]int16
}

type number int16

// The address of its field is taken in main.
type narrow struct{ n byte }

func show(m any, missing any) {
	v := reflect.ValueOf(m)
	var lines []string
	for it := v.MapRange(); it.Next(); {
		at := v.MapIndex(it.Key())
		lines = append(lines, fmt.Sprintf("%v=%v", it.Key(), it.Value()))
		if fmt.Sprint(at) != fmt.Sprint(it.Value()) {
			fmt.Println("MapIndex", at, "but the walk says", it.Value())
		}
	}
	sort.Strings(lines)
	fmt.Println(v.Type(), v.Len(), len(v.MapKeys()), lines, v.MapIndex(reflect.ValueOf(missing)).IsValid())

	// The same map again, made with reflect. Then half of it is deleted.
	c := reflect.MakeMapWithSize(v.Type(), v.Len()/2)
	for _, k := range v.MapKeys() {
		c.SetMapIndex(k, v.MapIndex(k))
	}
	fmt.Println(reflect.DeepEqual(m, c.Interface()), c.Len())
	for i, k := range c.MapKeys() {
		if i%2 == 0 {
			c.SetMapIndex(k, reflect.Value{})
		} else {
			c.SetMapIndex(k, reflect.Zero(v.Type().Elem()))
		}
	}
	fmt.Println(c.Len(), v.Len())
	c.Clear()
	fmt.Println(c.Len(), c.MapIndex(reflect.ValueOf(missing)).IsValid())
}

// Only reflect knows the type of a map with these keys.
type hidden struct {
	name string
	n    int
}

func onlyReflected() {
	var f func(map[hidden]int)
	m := reflect.MakeMap(reflect.TypeOf(f).In(0))
	m.SetMapIndex(reflect.ValueOf(hidden{"a", 1}), reflect.ValueOf(5))
	fmt.Println(m.Len(), m.MapIndex(reflect.ValueOf(hidden{"a", 1})), m.MapIndex(reflect.ValueOf(hidden{"a", 2})).IsValid())
}

// changed looks at an entry again after the map has changed.
func changed() {
	m := map[int]int{1: 1, 2: 2, 3: 3, 4: 4}
	it := reflect.ValueOf(m).MapRange()
	it.Next()
	first := int(it.Key().Int())
	it.Next()
	second := it.Key().Int()
	delete(m, first)
	m[5] = 5
	m[int(second)] = 7
	fmt.Println(it.Key().Int() == second, it.Value())
	n := 0
	for it.Next() {
		n++
	}
	fmt.Println(n == 2 || n == 3) // Go may or may not show the new one.
}

// walks looks at what an iterator shows after its map or the variable with the map has changed.
func walks() {
	m := map[int]int{1: 10, 2: 20, 3: 30, 4: 40}
	delete(m, 2)
	m[5] = 50
	it := reflect.ValueOf(&m).Elem().MapRange()
	it.Next()
	n := 1
	m = map[int]int{6: 60}
	for it.Next() {
		n++
	}
	fmt.Println(n)

	m = map[int]int{1: 10, 2: 20, 3: 30}
	it = reflect.ValueOf(m).MapRange()
	it.Next()
	delete(m, int(it.Key().Int()))
	fmt.Println(it.Value())

	nan := map[float64]int{math.NaN(): 9, 2: 2, 3: 3, 4: 4}
	for it = reflect.ValueOf(nan).MapRange(); it.Next(); {
		if k := it.Key().Float(); k != k {
			delete(nan, 2)
			nan[5] = 5
			fmt.Println(it.Value())
			break
		}
	}

	hidden := struct{ m map[int]int }{map[int]int{1: 11}}
	it = reflect.ValueOf(hidden).Field(0).MapRange()
	it.Next()
	fmt.Println(it.Value().CanInterface())
	delete(hidden.m, 1)
	fmt.Println(it.Value().CanInterface())
}

func panics(name string, f func()) {
	defer func() { fmt.Println(name, recover() != nil) }()
	f()
}

func main() {
	walks()
	panics("reset", func() { new(reflect.MapIter).Reset(reflect.ValueOf(3)) })
	panics("wrong key", func() { reflect.ValueOf(map[string]int(nil)).MapIndex(reflect.ValueOf(3)) })
	panics("no hash", func() { reflect.ValueOf(map[any]int(nil)).SetMapIndex(reflect.ValueOf([]int{1}), reflect.Value{}) })
	zeros := map[float64]int{0: 1}
	zeros[math.Copysign(0, -1)] = 2
	for k, v := range zeros {
		fmt.Println(math.Signbit(k), v)
	}
	onlyReflected()
	changed()
	x := narrow{1}
	p := &x.n
	*p++
	show(map[byte]narrow{1: {11}, 2: {22}, 3: {33}, 4: {44}, 5: {55}, 6: x}, byte(7))
	bytes := map[string]int8{}
	numbers := map[number]wide{}
	pairs := map[pair]bool{}
	for i := range 40 {
		name := fmt.Sprint("name", i)
		bytes[name] = int8(i)
		numbers[number(i*i)] = wide{a: int8(i), b: float64(i) / 4, c: [3]int16{1, 2, int16(i)}}
		pairs[pair{int8(i % 3), name}] = i%2 == 0
	}
	delete(bytes, "name3")
	delete(numbers, 4)
	show(bytes, "name3")
	show(numbers, number(4))
	show(pairs, pair{1, "name3"})
	show(map[bool][]string{true: {"a", "b"}, false: nil}, true)
	show(map[any]uint16{"a": 1, 2: 2, 2.5: 3, pair{1, "x"}: 4}, 3)
	show(map[[2]byte]string{{1, 2}: "abc", {}: ""}, [2]byte{1})
	show(map[int64]struct{}{7: {}, 8: {}}, int64(9))
	show(map[struct{}]int32{{}: 5}, struct{}{})
	show(map[struct{}]struct{}{{}: {}}, struct{}{})
	show(map[float32]*int{}, float32(1))
}
