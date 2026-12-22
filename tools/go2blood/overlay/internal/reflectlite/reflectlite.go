// Package reflectlite replaces Go's: here reflect needs no other package, so everyone can use it.
package reflectlite

import "reflect"

type (
	Type  = reflect.Type
	Value = reflect.Value
	Kind  = reflect.Kind
)

const (
	Ptr       = reflect.Pointer
	Interface = reflect.Interface
	Slice     = reflect.Slice
	String    = reflect.String
	Struct    = reflect.Struct
)

func TypeOf(i any) Type                { return reflect.TypeOf(i) }
func ValueOf(i any) Value              { return reflect.ValueOf(i) }
func Swapper(slice any) func(i, j int) { return reflect.Swapper(slice) }
