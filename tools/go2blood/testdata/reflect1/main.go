// Command reflect1 prints what package reflect finds in types and values, without package fmt.
package main

import (
	"os"
	"reflect"
	"strconv"

	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

type Color uint8

func (c Color) String() string { return "color " + strconv.Itoa(int(c)) }

type Base struct {
	ID   int32
	Note string `json:"note,omitempty" other:"a\"b"`
}

func (b *Base) Rename(s string) { b.Note = s }

type Pair[K comparable, V any] struct {
	Key   K
	Value V
}

type Thing struct {
	Base
	small  uint8
	Flag   bool
	Color  Color
	Next   *Thing
	List   []Color
	Table  map[string]int
	Any    any
	Pairs  []Pair[string, tspath.PathKey]
	Call   func(int, ...string) (bool, error)
	Fixed  [3]int16
	Nested struct {
		X, Y float32
	}
}

type Namer interface{ String() string }

var out []byte

func line(parts ...string) {
	for i, p := range parts {
		if i > 0 {
			out = append(out, ' ')
		}
		out = append(out, p...)
	}
	out = append(out, '\n')
}

func describe(t reflect.Type) {
	line(t.String(), "name", t.Name(), "pkg", t.PkgPath(), "kind", t.Kind().String(), "comparable", strconv.FormatBool(t.Comparable()))
	switch t.Kind() {
	case reflect.Struct:
		for f := range t.Fields() {
			line("  field", f.Name, f.Type.String(), "tag", string(f.Tag), "pkg", f.PkgPath, strconv.FormatBool(f.Anonymous))
		}
	case reflect.Func:
		for i := range t.NumIn() {
			line("  in", t.In(i).String())
		}
		for i := range t.NumOut() {
			line("  out", t.Out(i).String())
		}
		line("  variadic", strconv.FormatBool(t.IsVariadic()))
	}
}

func show(name string, v reflect.Value) {
	switch v.Kind() {
	case reflect.Int, reflect.Int16, reflect.Int32:
		line(name, "=", strconv.FormatInt(v.Int(), 10))
	case reflect.Uint8:
		line(name, "=", strconv.FormatUint(v.Uint(), 10))
	case reflect.String:
		line(name, "=", strconv.Quote(v.String()))
	case reflect.Bool:
		line(name, "=", strconv.FormatBool(v.Bool()))
	case reflect.Float32, reflect.Float64:
		line(name, "=", strconv.FormatFloat(v.Float(), 'g', -1, 64))
	case reflect.Struct:
		for i := range v.NumField() {
			show(name+"."+v.Type().Field(i).Name, v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			show(name+"["+strconv.Itoa(i)+"]", v.Index(i))
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			show(name+"["+it.Key().String()+"]", it.Value())
		}
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			line(name, "= nil")
		} else {
			show("*"+name, v.Elem())
		}
	default:
		line(name, "is", v.Kind().String(), strconv.FormatBool(v.IsNil()))
	}
}

func main() {
	thing := &Thing{
		Base: Base{ID: -7, Note: "hello"}, small: 200, Flag: true, Color: 3, List: []Color{1, 2, 255},
		Table: map[string]int{"one": 1}, Any: 1.5, Pairs: []Pair[string, tspath.PathKey]{{"a", "b"}}, Fixed: [3]int16{-1, 0, 300},
	}
	thing.Nested.X = 0.1
	thing.Next = &Thing{Any: Color(9)}
	for _, x := range []any{
		thing, *thing, Color(1), 1, "s", 1.5, true, []string{}, map[Color][]int{}, thing.Call, [2]bool{}, struct{}{},
		Pair[*Thing, []tspath.PathKey]{}, Pair[Color, map[string]Pair[int, any]]{}, byte(1), 'x', uintptr(1),
		struct {
			A int `json:"a"`
			error
		}{},
	} {
		describe(reflect.TypeOf(x))
	}
	describe(reflect.TypeFor[error]())
	describe(reflect.TypeFor[any]())
	describe(reflect.TypeFor[Namer]())
	describe(reflect.TypeOf(thing).Elem().Field(8).Type)
	show("thing", reflect.ValueOf(thing))

	v := reflect.ValueOf(thing).Elem()
	v.FieldByName("Flag").SetBool(false)
	v.FieldByName("Color").SetUint(77)
	v.FieldByName("ID").SetInt(123456)
	v.FieldByName("Note").SetString("changed")
	v.FieldByName("Any").Set(reflect.ValueOf([]int{4, 5}))
	v.FieldByName("Fixed").Index(1).SetInt(-5)
	v.FieldByName("List").Set(reflect.Append(v.FieldByName("List"), reflect.ValueOf(Color(8))))
	v.FieldByName("Table").SetMapIndex(reflect.ValueOf("two"), reflect.ValueOf(2))
	v.FieldByName("Table").SetMapIndex(reflect.ValueOf("one"), reflect.Value{})
	v.FieldByName("Nested").Field(1).SetFloat(2.5)
	v.FieldByName("Next").Elem().FieldByName("Flag").Set(reflect.ValueOf(true))
	show("thing", v)

	namer := reflect.TypeFor[Namer]()
	for _, x := range []any{Color(1), new(Color), thing, 5} {
		t := reflect.TypeOf(x)
		line(t.String(), "implements", strconv.FormatBool(t.Implements(namer)))
	}
	if n, ok := reflect.TypeAssert[Namer](v.FieldByName("Color")); ok {
		line("method", n.String())
	}
	_, ok := reflect.TypeAssert[Namer](v.FieldByName("Flag"))
	line("bool has the method", strconv.FormatBool(ok))

	join := func(sep string, list ...string) (string, int) {
		r := ""
		for _, s := range list {
			r += sep + s
		}
		return r, len(list)
	}
	res := reflect.ValueOf(join).Call([]reflect.Value{reflect.ValueOf("-"), reflect.ValueOf("a"), reflect.ValueOf("b")})
	show("result", res[0])
	show("result", res[1])

	m := reflect.MakeMap(reflect.TypeFor[map[string]int]())
	m.SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf(5))
	show("made", m)
	p := reflect.New(reflect.TypeFor[Base]())
	p.Interface().(*Base).Rename("by method")
	show("new", p)
	s := reflect.MakeSlice(reflect.SliceOf(reflect.TypeFor[uintptr]()), 2, 4)
	line(s.Type().String(), strconv.Itoa(s.Len()), strconv.Itoa(s.Cap()), reflect.PointerTo(s.Type()).String())
	line("deep", strconv.FormatBool(reflect.DeepEqual(thing, thing)), strconv.FormatBool(reflect.DeepEqual(*thing, *thing.Next)),
		strconv.FormatBool(reflect.DeepEqual(map[string][]int{"a": {1}}, map[string][]int{"a": {1}})),
		strconv.FormatBool(reflect.DeepEqual(map[string][]int{"a": {1}}, map[string][]int{"a": {2}})))
	line("equal", strconv.FormatBool(any(Pair[string, int]{"a", 1}) == any(Pair[string, int]{"a", 1})), strconv.FormatBool(any([2]string{"a", "b"}) == any([2]string{"a", "c"})))
	line(reflect.ValueOf(3.99).Convert(reflect.TypeFor[int]()).String(), reflect.ValueOf("héllo").Convert(reflect.TypeFor[[]rune]()).Index(1).Convert(reflect.TypeFor[string]()).String())
	line("zero", strconv.FormatBool(reflect.ValueOf(Thing{}).IsZero()), strconv.FormatBool(v.IsZero()))
	write(out)
}

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }
