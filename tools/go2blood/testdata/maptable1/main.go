// Package variables that start as a map with constants. Their entries are part of the program's data.
package main

import "sort"

type kind int16

const (
	first kind = iota + 1
	second
	third
)

type entry struct {
	short bool
	name  string
	list  []string
	next  *entry
}

type operation func(int) int

// The address of its field is taken below, so a pointer must be able to point there.
type narrow struct{ n byte }

func same[T any](x T) T { return x }

func double(n int) int { return n * 2 }
func square(n int) int { return n * n }

var (
	three  = map[string]kind{"first": first, "second": second, "third": third}
	eight  = map[kind]float32{1: 1.5, 2: 2.5, 3: 3.5, 4: 4.5, 5: 5.5, 6: 6.5, 7: 7.5, 8: 8.5}
	twenty = map[rune]string{
		'a': "A", 'b': "B", 'c': "C", 'd': "D", 'e': "E", 'f': "F", 'g': "G", 'h': "H", 'i': "I", 'j': "J",
		'k': "K", 'l': "L", 'm': "M", 'n': "N", 'o': "O", 'p': "P", 'q': "Q", 'r': "R", 'ß': "SS", 'ŉ': "\u02bcN",
	}
	entries = map[string]entry{
		"one": {short: true, name: "One", list: []string{"a", "b"}},
		"two": {name: "Two", next: &entry{name: "inner"}},
		"":    {},
	}
	pointers   = map[uint8]*entry{1: {name: "p1"}, 2: {name: "p2", list: []string{"x"}}, 3: nil}
	operations = map[string]operation{"double": double, "square": square, "same": same}
	narrows    = map[byte]narrow{1: {11}, 2: {22}, 3: {33}, 4: {44}, 5: {55}}
	mixed      = map[any]string{1: "int", "1": "string", 1.5: "float", kind(1): "kind"}
	later      = map[string]int{"length": len(three), "constant": 7} // Not all of it is constant.
	none       = map[string]int{}
)

func main() {
	println(len(three), three["first"], three["third"], three["fourth"])
	sum := float32(0)
	for _, v := range eight {
		sum += v
	}
	println(len(eight), sum == 40, eight[8] == 8.5)
	eight[9] = 9.5
	delete(eight, 1)
	println(len(eight), eight[1] == 0, eight[9] == 9.5)
	var letters []string
	for k, v := range twenty {
		letters = append(letters, string(k)+v)
	}
	sort.Strings(letters)
	for _, s := range letters {
		print(s, " ")
	}
	println(len(twenty), twenty['ß'], twenty['z'] == "")
	for i := range rune(1000) {
		twenty[i+1000] = "new"
	}
	println(len(twenty), twenty['ŉ'], twenty['a'], twenty[1999])
	one := entries["one"]
	one.list[0] = "changed"
	println(one.short, one.name, len(one.list), entries["one"].list[0], entries["two"].next.name, entries["two"].list == nil, entries[""].name == "")
	pointers[1].name = "changed"
	println(pointers[1].name, pointers[2].list[0], pointers[3] == nil, len(pointers))
	println(operations["double"](21), operations["square"](5), operations["same"](3))
	one8 := narrows[1]
	p := &one8.n
	*p++
	println(one8.n, narrows[1].n, narrows[2].n, narrows[5].n, narrows[6].n)
	println(mixed[1], mixed["1"], mixed[1.5], mixed[first], mixed[2] == "")
	println(later["length"], later["constant"], len(none))
	none["x"]++
	println(none["x"], len(none))
}
