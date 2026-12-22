package cmp

import "reflect"

// retrieveUnexportedField gives a field as if it were exported. The original makes a pointer to it, which
// is not possible for every field here: see VariableAt.
func retrieveUnexportedField(v reflect.Value, f reflect.StructField, addr bool) reflect.Value {
	ve := reflect.VariableAt(f.Type, v.UnsafeAddr()+f.Offset)
	if addr {
		return ve
	}
	if ve.Kind() == reflect.Interface && ve.IsNil() {
		return reflect.Zero(f.Type)
	}
	return reflect.ValueOf(ve.Interface()).Convert(f.Type)
}
