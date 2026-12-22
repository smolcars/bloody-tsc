package reflect

import "math"

func (t *rtype) ConvertibleTo(u Type) bool {
	if u == nil {
		panic("reflect: nil type passed to Type.ConvertibleTo")
	}
	return convertible(u.common(), t)
}

func isInt(k Kind) bool   { return k >= Int && k <= Int64 }
func isUint(k Kind) bool  { return k >= Uint && k <= Uintptr }
func isFloat(k Kind) bool { return k == Float32 || k == Float64 }

// isText says if t is []byte or []rune.
func isText(t *rtype) bool {
	return t.Kind() == Slice && t.elem.pkgPath == "" && (t.elem.Kind() == Uint8 || t.elem.Kind() == Int32)
}

func convertible(to, from *rtype) bool {
	a, b := from.Kind(), to.Kind()
	switch {
	case isInt(a) || isUint(a):
		if isInt(b) || isUint(b) || isFloat(b) || b == String {
			return true
		}
	case isFloat(a):
		if isInt(b) || isUint(b) || isFloat(b) {
			return true
		}
	case a == Complex64 || a == Complex128:
		return b == Complex64 || b == Complex128
	case a == String && isText(to), b == String && isText(from):
		return true
	case a == Slice && b == Array && from.elem == to.elem:
		return true
	}
	if sameUnderlying(to, from, false) {
		return true
	}
	if a == Pointer && b == Pointer && from.name == "" && to.name == "" && sameUnderlying(to.elem, from.elem, false) {
		return true
	}
	return b == Interface && implements(to, from)
}

func (v Value) CanConvert(t Type) bool {
	if !v.Type().ConvertibleTo(t) {
		return false
	}
	return !(v.Kind() == Slice && t.Kind() == Array && t.Len() > v.Len())
}

// Convert is T(v).
func (v Value) Convert(t Type) Value {
	to := t.common()
	if !convertible(to, v.typ) {
		panic("reflect.Value.Convert: value of type " + v.typ.str + " cannot be converted to type " + to.str)
	}
	r := v.convert(to)
	r.flag |= v.flag & flagReadOnly
	return r
}

// number makes a value of a numeric type from the bits that fit into a word.
func number(t *rtype, x uint64) Value {
	bits := 64 - t.size*8
	if isInt(t.Kind()) {
		x = uint64(int64(x<<bits) >> bits)
	} else {
		x = x << bits >> bits
	}
	return Value{typ: t, flag: flagWord, at: uintptr(x)}
}

func float(t *rtype, x float64) Value {
	if t.Kind() == Float32 {
		x = float64(float32(x))
	}
	return Value{typ: t, flag: flagWord, at: uintptr(math.Float64bits(x))}
}

func (v Value) convert(to *rtype) Value {
	a, b := v.Kind(), to.Kind()
	text := func(s string) Value { return Value{typ: to, flag: flagWord, at: uintptr(stringBits(s))} }
	switch {
	case isInt(a) || isUint(a):
		x := v.word()
		switch {
		case isInt(b) || isUint(b):
			return number(to, x)
		case isFloat(b) && isInt(a):
			return float(to, float64(int64(x)))
		case isFloat(b):
			return float(to, float64(x))
		case b == String:
			s := "\uFFFD"
			if isInt(a) && int64(rune(x)) == int64(x) || isUint(a) && x <= math.MaxInt32 {
				s = string(rune(x))
			}
			return text(s)
		}
	case isFloat(a):
		switch {
		case isInt(b):
			return number(to, uint64(int64(v.Float())))
		case isUint(b):
			return number(to, uint64(v.Float()))
		case isFloat(b):
			return float(to, v.Float())
		}
	case a == Complex64 || a == Complex128:
		r := New(to).Elem()
		r.SetComplex(v.Complex())
		r.flag = 0
		return r
	case a == String && isText(to):
		var r Value
		if to.elem.Kind() == Uint8 {
			r = ValueOf([]byte(v.String()))
		} else {
			r = ValueOf([]rune(v.String()))
		}
		r.typ = to
		return r
	case b == String && isText(v.typ):
		if v.typ.elem.Kind() == Uint8 {
			return text(string(v.Bytes()))
		}
		var s []rune
		for i := range v.Len() {
			s = append(s, rune(v.Index(i).Int()))
		}
		return text(string(s))
	case a == Slice && b == Array:
		if to.length > v.Len() {
			panic("reflect: cannot convert slice with length " + itoa(v.Len()) + " to array with length " + itoa(to.length))
		}
		at := alloc(to.size)
		copyMemory(at, uintptr(load64(v.at)), to.size)
		return Value{typ: to, at: at}
	}
	if b == Interface {
		return interfaceValue(to, v.box())
	}
	r := v
	if r.flag&flagAddr != 0 {
		r.flag = 0
		r.at = alloc(v.typ.size)
		v.copyTo(r.at)
	}
	r.typ = to
	return r
}
