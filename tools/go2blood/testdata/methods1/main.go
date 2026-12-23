// Command methods1 finds methods by their name and calls them.
package main

import (
	"fmt"
	"reflect"
	"strings"
)

type Shape interface {
	Area() float64
	Scale(by float64, times ...int) Shape
}

type Square struct{ Side float64 }

func (s Square) Area() float64 { return s.Side * s.Side }
func (s Square) Scale(by float64, times ...int) Shape {
	for _, n := range times {
		by *= float64(n)
	}
	return Square{s.Side * by}
}
func (s *Square) Grow(n float64) { s.Side += n }
func (s *Square) Two() (int, error) {
	return int(s.Side) * 2, fmt.Errorf("side %v", s.Side)
}

// Tile has the methods of what it embeds.
type Tile struct {
	name string
	*Square
}

type Label string

func (l Label) Upper() string          { return strings.ToUpper(string(l)) }
func (l Label) Equal(other Label) bool { return strings.EqualFold(string(l), string(other)) }

type Box[T any] struct{ V T }

func (b Box[T]) GetValue() T        { return b.V }
func (b *Box[T]) SetValue(v T) bool { b.V = v; return true }

func call(x any, name string, args ...any) {
	m := reflect.ValueOf(x).MethodByName(name)
	if !m.IsValid() {
		fmt.Printf("%T has no %s\n", x, name)
		return
	}
	var in []reflect.Value
	for _, a := range args {
		in = append(in, reflect.ValueOf(a))
	}
	fmt.Printf("%T.%s %v:", x, name, m.Type())
	for _, r := range m.Call(in) {
		fmt.Printf(" %v", r.Interface())
	}
	fmt.Println()
}

func main() {
	s := &Square{3}
	call(s, "Area")
	call(*s, "Area")
	call(s, "Grow", 1.5)
	call(*s, "Grow", 1.5)
	call(s, "Two")
	call(s, "Scale", 2.0, 3, 4)
	call(Label("abc"), "Upper")
	call(Box[string]{"in"}, "Get"+strings.Title("value"))
	call(&Box[[]int]{}, "Set"+strings.Title("value"), []int{1, 2})
	call(5, "Area")

	// Methods of an embedded field are found by a constant name only: see byname.go.
	tile := reflect.ValueOf(Tile{"t", s})
	tile.MethodByName("Grow").Call([]reflect.Value{reflect.ValueOf(0.5)})
	fmt.Println(tile.MethodByName("Area").Call(nil)[0], tile.MethodByName("Area").Type())

	// The table keeps what is bound, and the type has the method as a function.
	area := reflect.ValueOf(s).MethodByName("Area").Interface().(func() float64)
	s.Side = 10
	fmt.Println(area(), s.Area())
	bound := reflect.ValueOf(*s).MethodByName("Area").Interface().(func() float64)
	s.Side = 20
	fmt.Println(bound())
	m, ok := reflect.TypeOf(Label("")).MethodByName("Equal")
	fmt.Println(m.Name, m.Type, ok, m.IsExported())
	fmt.Println(m.Func.Call([]reflect.Value{reflect.ValueOf(Label("x")), reflect.ValueOf(Label("X"))})[0])
	_, ok = reflect.TypeOf("").MethodByName("Equal")
	fmt.Println(ok)

	i := reflect.TypeFor[Shape]()
	for n := range i.NumMethod() {
		fmt.Println(i.Method(n).Name, i.Method(n).Type)
	}
	var shape Shape = s
	v := reflect.ValueOf(&shape).Elem()
	fmt.Println(v.Type(), v.MethodByName("Area").Call(nil)[0])
}
