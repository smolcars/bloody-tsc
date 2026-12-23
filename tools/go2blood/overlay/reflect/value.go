package reflect

import (
	"iter"
	"math"
	"unsafe"
)

// Value is a Go value: its type and its address.
type Value struct {
	typ  *rtype
	flag flag
	at   uintptr // where the value is. With flagWord it is the value itself, as an interface holds it
}

type flag uint32

const (
	flagWord     flag = 1 << iota
	flagAddr          // a variable, not a copy
	flagReadOnly      // found through a field that is not exported
	flagExact         // the address of a small element. No pointer can hold it, so at is the address
)

// How an interface holds a value: see rt.Iface.
const (
	boxBits uint32 = iota
	boxString
	boxFloat
	boxCopy
	boxMap
)

func (t *rtype) box() uint32 {
	switch t.Kind() {
	case String:
		return boxString
	case Float32, Float64:
		return boxFloat
	case Complex64, Complex128, Array, Func, Interface, Slice, Struct:
		return boxCopy
	case Map:
		return boxMap
	}
	return boxBits
}

// A ValueError is the panic of a method on a value that does not have it.
type ValueError struct {
	Method string
	Kind   Kind
}

func (e *ValueError) Error() string {
	if e.Kind == Invalid {
		return "reflect: call of " + e.Method + " on zero Value"
	}
	return "reflect: call of " + e.Method + " on " + e.Kind.String() + " Value"
}

func (v Value) bad(method string) {
	panic((&ValueError{"reflect.Value." + method, v.Kind()}).Error())
}

func (v Value) must(k Kind, method string) {
	if v.Kind() != k {
		v.bad(method)
	}
}

func (v Value) mustSet(method string) {
	if v.flag&flagReadOnly != 0 {
		panic("reflect: reflect.Value." + method + " using value obtained using unexported field")
	}
	if v.flag&flagAddr == 0 {
		panic("reflect: reflect.Value." + method + " using unaddressable value")
	}
}

// ValueOf gives the value in an interface.
func ValueOf(i any) Value {
	if i == nil {
		return Value{}
	}
	return inInterface(ifaceType(i), ifaceKind(i), ifaceData(i))
}

func inInterface(typ, kind uint32, data uint64) Value {
	if kind == boxCopy {
		return Value{typ: typeAt(typ), at: uintptr(data) * 8}
	}
	return Value{typ: typeAt(typ), flag: flagWord, at: uintptr(data)}
}

// word gives a value of up to 8 bytes as an interface holds it.
func (v Value) word() uint64 {
	if v.flag&flagExact != 0 {
		panic("reflect: no pointer can point to this " + v.typ.elem.str + ", its address is not a multiple of 8")
	}
	if v.flag&flagWord != 0 {
		return uint64(v.at)
	}
	switch v.typ.Kind() {
	case Bool, Uint8:
		return uint64(load8(v.at))
	case Uint16:
		return uint64(load16(v.at))
	case Uint32, Pointer, Map, Chan, UnsafePointer:
		return uint64(load32(v.at))
	case Int8:
		return uint64(int8(load8(v.at)))
	case Int16:
		return uint64(int16(load16(v.at)))
	case Int32:
		return uint64(int32(load32(v.at)))
	case Float32:
		return math.Float64bits(float64(math.Float32frombits(load32(v.at))))
	}
	return load64(v.at)
}

// setWord is the opposite of word.
func setWord(at uintptr, t *rtype, x uint64) {
	if t.Kind() == Float32 {
		store32(at, math.Float32bits(float32(math.Float64frombits(x))))
		return
	}
	switch t.size {
	case 1:
		store8(at, uint8(x))
	case 2:
		store16(at, uint16(x))
	case 4:
		store32(at, uint32(x))
	default:
		store64(at, x)
	}
}

// copyTo writes the value to a place for its type.
func (v Value) copyTo(at uintptr) {
	if v.flag&flagWord != 0 {
		setWord(at, v.typ, v.word())
	} else {
		copyMemory(at, v.at, v.typ.size)
	}
}

// inMemory gives the address of the value, or of a copy.
func (v Value) inMemory() uintptr {
	if v.flag&flagWord == 0 {
		return v.at
	}
	at := alloc(v.typ.size)
	v.copyTo(at)
	return at
}

// box makes an interface of the value.
func (v Value) box() any {
	if v.typ.Kind() == Interface {
		return makeIface(load32(v.at), load32(v.at+4), load64(v.at+8))
	}
	kind := v.typ.box()
	if kind != boxCopy {
		return makeIface(v.typ.id, kind, v.word())
	}
	at := v.at
	if v.flag&flagAddr != 0 || at%8 != 0 {
		at = alloc(v.typ.size)
		copyMemory(at, v.at, v.typ.size)
	}
	return makeIface(v.typ.id, boxCopy, uint64(at/8))
}

func (v Value) IsValid() bool { return v.typ != nil }

func (v Value) Kind() Kind {
	if v.typ == nil {
		return Invalid
	}
	return Kind(v.typ.kind)
}

func (v Value) Type() Type {
	if v.typ == nil {
		v.bad("Type")
	}
	return v.typ
}

func (v Value) CanAddr() bool    { return v.flag&flagAddr != 0 }
func (v Value) CanSet() bool     { return v.flag&(flagAddr|flagReadOnly) == flagAddr }
func (v Value) CanInt() bool     { return v.Kind() >= Int && v.Kind() <= Int64 }
func (v Value) CanUint() bool    { return v.Kind() >= Uint && v.Kind() <= Uintptr }
func (v Value) CanFloat() bool   { return v.Kind() == Float32 || v.Kind() == Float64 }
func (v Value) CanComplex() bool { return v.Kind() == Complex64 || v.Kind() == Complex128 }
func (v Value) CanInterface() bool {
	if v.typ == nil {
		v.bad("CanInterface")
	}
	return v.flag&flagReadOnly == 0
}

func (v Value) Interface() any {
	if v.typ == nil {
		v.bad("Interface")
	}
	if v.flag&flagReadOnly != 0 {
		panic("reflect.Value.Interface: cannot return value obtained from unexported field or method")
	}
	return v.box()
}

// TypeAssert is v.Interface().(T).
func TypeAssert[T any](v Value) (T, bool) {
	x, ok := v.Interface().(T)
	return x, ok
}

// Addr gives the pointer to a variable. A pointer can only point to a multiple of 8. The translator puts
// fields whose type has methods on its pointer there. Other small fields and elements may be elsewhere.
// Their Addr is only good for Pointer and Elem.
func (v Value) Addr() Value {
	if v.flag&flagAddr == 0 {
		panic("reflect.Value.Addr of unaddressable value")
	}
	if v.at%8 != 0 {
		return Value{typ: pointerTo(v.typ), flag: flagWord | flagExact | v.flag&flagReadOnly, at: v.at}
	}
	return Value{typ: pointerTo(v.typ), flag: flagWord | v.flag&flagReadOnly, at: v.at / 8}
}

func (v Value) UnsafeAddr() uintptr {
	if v.flag&flagAddr == 0 {
		panic("reflect.Value.UnsafeAddr of unaddressable value")
	}
	return v.at
}

func (v Value) Bool() bool {
	v.must(Bool, "Bool")
	return v.word() != 0
}

func (v Value) Int() int64 {
	if !v.CanInt() {
		v.bad("Int")
	}
	return int64(v.word())
}

func (v Value) Uint() uint64 {
	if !v.CanUint() {
		v.bad("Uint")
	}
	return v.word()
}

func (v Value) Float() float64 {
	if !v.CanFloat() {
		v.bad("Float")
	}
	return math.Float64frombits(v.word())
}

func (v Value) Complex() complex128 {
	if !v.CanComplex() {
		v.bad("Complex")
	}
	return complex(math.Float64frombits(load64(v.at)), math.Float64frombits(load64(v.at+8)))
}

// String gives the text of a string. For other kinds it names the type, it does not fail.
func (v Value) String() string {
	switch v.Kind() {
	case Invalid:
		return "<invalid Value>"
	case String:
		return stringOf(v.word())
	}
	return "<" + v.typ.str + " Value>"
}

func (v Value) Bytes() []byte {
	switch v.Kind() {
	case Slice:
		if v.typ.elem.Kind() != Uint8 {
			panic("reflect.Value.Bytes of non-byte slice")
		}
		return bytesAt(uintptr(load64(v.at)), v.Len(), v.Cap())
	case Array:
		if v.typ.elem.Kind() != Uint8 {
			panic("reflect.Value.Bytes of non-byte array")
		}
		if !v.CanAddr() {
			panic("reflect.Value.Bytes of unaddressable byte array")
		}
		return bytesAt(v.at, v.typ.length, v.typ.length)
	}
	v.bad("Bytes")
	return nil
}

func (v Value) IsNil() bool {
	switch v.Kind() {
	case Pointer, Map, Chan, UnsafePointer:
		if v.flag&flagExact != 0 {
			return false
		}
		return v.word() == 0
	case Func, Interface:
		return load32(v.at) == 0
	case Slice:
		return load64(v.at) == 0
	}
	v.bad("IsNil")
	return false
}

// IsZero looks at the bits, except for floats: -0 is not zero, as in Go.
func (v Value) IsZero() bool {
	switch v.Kind() {
	case Invalid:
		v.bad("IsZero")
	case Array:
		for i := range v.typ.length {
			if !v.Index(i).IsZero() {
				return false
			}
		}
		return true
	case Struct:
		for i := range v.typ.fields {
			if !v.Field(i).IsZero() && v.typ.fields[i].name != "_" {
				return false
			}
		}
		return true
	case Complex64, Complex128:
		return load64(v.at) == 0 && load64(v.at+8) == 0
	case String:
		return v.Len() == 0
	case Func, Interface, Pointer, Slice:
		return v.IsNil()
	}
	return v.word() == 0
}

func (v Value) Len() int {
	switch v.Kind() {
	case Slice:
		return int(load32(v.at + 8))
	case String:
		return len(stringOf(v.word()))
	case Array:
		return v.typ.length
	case Map:
		return mapLen(uint32(v.word()))
	case Pointer:
		if v.typ.elem.Kind() == Array {
			return v.typ.elem.length
		}
	}
	v.bad("Len")
	return 0
}

func (v Value) Cap() int {
	switch v.Kind() {
	case Slice:
		return int(load32(v.at + 12))
	case Array:
		return v.typ.length
	case Pointer:
		if v.typ.elem.Kind() == Array {
			return v.typ.elem.length
		}
	}
	v.bad("Cap")
	return 0
}

// Elem gives what a pointer points to or what an interface holds.
func (v Value) Elem() Value {
	switch v.Kind() {
	case Interface:
		typ := load32(v.at)
		if typ == 0 {
			return Value{}
		}
		x := inInterface(typ, load32(v.at+4), load64(v.at+8))
		x.flag |= v.flag & flagReadOnly
		return x
	case Pointer:
		if v.flag&flagExact != 0 {
			return Value{typ: v.typ.elem, flag: flagAddr | v.flag&flagReadOnly, at: v.at}
		}
		h := v.word()
		if h == 0 {
			return Value{}
		}
		return Value{typ: v.typ.elem, flag: flagAddr | v.flag&flagReadOnly, at: uintptr(h) * 8}
	}
	v.bad("Elem")
	return Value{}
}

// Indirect gives what v points to, or v.
func Indirect(v Value) Value {
	if v.Kind() != Pointer {
		return v
	}
	return v.Elem()
}

func (v Value) NumField() int {
	v.must(Struct, "NumField")
	return len(v.typ.fields)
}

// Fields lists the fields of a struct.
func (v Value) Fields() iter.Seq2[StructField, Value] {
	t := v.Type()
	if t.Kind() != Struct {
		panic("reflect: Fields of non-struct type " + t.String())
	}
	return func(yield func(StructField, Value) bool) {
		for i := range v.NumField() {
			if !yield(t.Field(i), v.Field(i)) {
				return
			}
		}
	}
}

func (v Value) Field(i int) Value {
	v.must(Struct, "Field")
	if i < 0 || i >= len(v.typ.fields) {
		panic("reflect: Field index out of range")
	}
	f := &v.typ.fields[i]
	x := Value{typ: f.typ, flag: v.flag & (flagAddr | flagReadOnly), at: v.at + f.off}
	if f.pkgPath != "" {
		x.flag |= flagReadOnly
	}
	return x
}

func (v Value) FieldByIndex(index []int) Value {
	for i, x := range index {
		if i > 0 && v.Kind() == Pointer && v.typ.elem.Kind() == Struct {
			if v.IsNil() {
				panic("reflect: indirection through nil pointer to embedded struct")
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v
}

func (v Value) FieldByName(name string) Value {
	v.must(Struct, "FieldByName")
	if f, ok := v.typ.FieldByName(name); ok {
		return v.FieldByIndex(f.Index)
	}
	return Value{}
}

func (v Value) FieldByNameFunc(match func(string) bool) Value {
	if f, ok := v.typ.FieldByNameFunc(match); ok {
		return v.FieldByIndex(f.Index)
	}
	return Value{}
}

func (v Value) Index(i int) Value {
	switch v.Kind() {
	case Array:
		if uint(i) >= uint(v.typ.length) {
			panic("reflect: array index out of range")
		}
		return Value{typ: v.typ.elem, flag: v.flag & (flagAddr | flagReadOnly), at: v.at + uintptr(i)*v.typ.elem.size}
	case Slice:
		if uint(i) >= uint(v.Len()) {
			panic("reflect: slice index out of range")
		}
		return Value{typ: v.typ.elem, flag: flagAddr | v.flag&flagReadOnly, at: uintptr(load64(v.at)) + uintptr(i)*v.typ.elem.size}
	case String:
		s := stringOf(v.word())
		if uint(i) >= uint(len(s)) {
			panic("reflect: string index out of range")
		}
		x := ValueOf(s[i])
		x.flag |= v.flag & flagReadOnly
		return x
	}
	v.bad("Index")
	return Value{}
}

// Pointer gives the address that a value refers to.
func (v Value) Pointer() uintptr {
	switch v.Kind() {
	case Pointer, Map, Chan, UnsafePointer:
		if v.flag&flagExact != 0 {
			return v.at
		}
		return uintptr(v.word()) * 8
	case Slice:
		return uintptr(load64(v.at))
	case Func:
		return uintptr(load32(v.at))
	case String:
		return uintptr(v.word() >> 28)
	}
	v.bad("Pointer")
	return 0
}

// UnsafePointer panics for an address that no pointer can hold.
func (v Value) UnsafePointer() unsafe.Pointer { return unsafe.Pointer(v.Pointer()) }

// assignTo gives v as a value of type t, which it must be assignable to.
func (v Value) assignTo(t *rtype, what string) Value {
	if v.typ == nil {
		panic("reflect: call of " + what + " on zero Value")
	}
	if v.flag&flagReadOnly != 0 {
		panic("reflect: " + what + " using value obtained using unexported field")
	}
	if v.typ == t {
		return v
	}
	if !assignable(t, v.typ) {
		panic(what + ": value of type " + v.typ.str + " is not assignable to type " + t.str)
	}
	if t.Kind() == Interface {
		return interfaceValue(t, v.box())
	}
	v.typ = t
	return v
}

// interfaceValue puts an interface into memory as a value of the interface type t.
func interfaceValue(t *rtype, i any) Value {
	at := alloc(16)
	if i != nil {
		store32(at, ifaceType(i))
		store32(at+4, ifaceKind(i))
		store64(at+8, ifaceData(i))
	}
	return Value{typ: t, at: at}
}

func (v Value) Set(x Value) {
	v.mustSet("Set")
	x.assignTo(v.typ, "reflect.Set").copyTo(v.at)
}

func (v Value) SetZero() {
	v.mustSet("SetZero")
	zeroMemory(v.at, v.typ.size)
}

func (v Value) SetBool(x bool) {
	v.mustSet("SetBool")
	v.must(Bool, "SetBool")
	b := uint8(0)
	if x {
		b = 1
	}
	store8(v.at, b)
}

func (v Value) SetInt(x int64) {
	v.mustSet("SetInt")
	if !v.CanInt() {
		v.bad("SetInt")
	}
	setWord(v.at, v.typ, uint64(x))
}

func (v Value) SetUint(x uint64) {
	v.mustSet("SetUint")
	if !v.CanUint() {
		v.bad("SetUint")
	}
	setWord(v.at, v.typ, x)
}

func (v Value) SetFloat(x float64) {
	v.mustSet("SetFloat")
	if !v.CanFloat() {
		v.bad("SetFloat")
	}
	setWord(v.at, v.typ, math.Float64bits(x))
}

func (v Value) SetComplex(x complex128) {
	v.mustSet("SetComplex")
	if !v.CanComplex() {
		v.bad("SetComplex")
	}
	store64(v.at, math.Float64bits(real(x)))
	store64(v.at+8, math.Float64bits(imag(x)))
}

func (v Value) SetString(x string) {
	v.mustSet("SetString")
	v.must(String, "SetString")
	store64(v.at, stringBits(x))
}

func (v Value) SetBytes(x []byte) {
	v.mustSet("SetBytes")
	v.must(Slice, "SetBytes")
	if v.typ.elem.Kind() != Uint8 {
		panic("reflect.Value.SetBytes of non-byte slice")
	}
	copyMemory(v.at, ValueOf(x).at, 16)
}

func (v Value) SetPointer(x unsafe.Pointer) {
	v.mustSet("SetPointer")
	v.must(UnsafePointer, "SetPointer")
	store32(v.at, uint32(uintptr(x)/8))
}

func (v Value) SetLen(n int) {
	v.mustSet("SetLen")
	v.must(Slice, "SetLen")
	if uint(n) > uint(v.Cap()) {
		panic("reflect: slice length out of range in SetLen")
	}
	store32(v.at+8, uint32(n))
}

func (v Value) SetCap(n int) {
	v.mustSet("SetCap")
	v.must(Slice, "SetCap")
	if n < v.Len() || n > v.Cap() {
		panic("reflect: slice capacity out of range in SetCap")
	}
	store32(v.at+12, uint32(n))
}

func overflowFloat32(x float64) bool {
	if x < 0 {
		x = -x
	}
	return math.MaxFloat32 < x && x <= math.MaxFloat64
}

func (v Value) OverflowInt(x int64) bool {
	if !v.CanInt() {
		v.bad("OverflowInt")
	}
	return v.typ.OverflowInt(x)
}

func (v Value) OverflowUint(x uint64) bool {
	if !v.CanUint() {
		v.bad("OverflowUint")
	}
	return v.typ.OverflowUint(x)
}

func (v Value) OverflowFloat(x float64) bool {
	if !v.CanFloat() {
		v.bad("OverflowFloat")
	}
	return v.typ.OverflowFloat(x)
}

func (v Value) OverflowComplex(x complex128) bool { return v.typ.OverflowComplex(x) }

// New gives a pointer to a new zero value.
func New(t Type) Value {
	if t == nil {
		panic("reflect: New(nil)")
	}
	r := t.common()
	return Value{typ: pointerTo(r), flag: flagWord, at: alloc(r.size) / 8}
}

// NewAt gives a pointer of type *t to p.
func NewAt(t Type, p unsafe.Pointer) Value {
	return Value{typ: pointerTo(t.common()), flag: flagWord, at: uintptr(p) / 8}
}

// VariableAt gives the variable of type t at an address. Go's package has no such function: there,
// NewAt(t, p).Elem() is the same.
func VariableAt(t Type, address uintptr) Value {
	return Value{typ: t.common(), flag: flagAddr, at: address}
}

// Zero gives the zero value of a type. The heap is zero at address 0, for more bytes than any type has.
func Zero(t Type) Value {
	if t == nil {
		panic("reflect: Zero(nil)")
	}
	r := t.common()
	if r.box() != boxCopy {
		return Value{typ: r, flag: flagWord}
	}
	return Value{typ: r}
}

func sliceValue(t *rtype, at uintptr, n, c int) Value {
	head := alloc(16)
	store64(head, uint64(at))
	store32(head+8, uint32(n))
	store32(head+12, uint32(c))
	return Value{typ: t, at: head}
}

func MakeSlice(t Type, n, c int) Value {
	if t.Kind() != Slice {
		panic("reflect.MakeSlice of non-slice type")
	}
	if n < 0 || c < n {
		panic("reflect.MakeSlice: bad length or capacity")
	}
	r := t.common()
	return sliceValue(r, alloc(uintptr(c)*r.elem.size), n, c)
}

func (v Value) Slice(i, j int) Value {
	switch v.Kind() {
	case String:
		s := stringOf(v.word())[i:j]
		return Value{typ: v.typ, flag: flagWord | v.flag&flagReadOnly, at: uintptr(stringBits(s))}
	case Slice, Array:
		return v.Slice3(i, j, v.Cap())
	}
	v.bad("Slice")
	return Value{}
}

func (v Value) Slice3(i, j, k int) Value {
	var base uintptr
	typ := v.typ
	switch v.Kind() {
	case Slice:
		base = uintptr(load64(v.at))
	case Array:
		if v.flag&flagAddr == 0 {
			panic("reflect.Value.Slice: slice of unaddressable array")
		}
		base = v.at
		typ = SliceOf(typ.elem).common()
	default:
		v.bad("Slice3")
	}
	if i < 0 || j < i || k < j || k > v.Cap() {
		panic("reflect.Value.Slice: slice index out of bounds")
	}
	s := sliceValue(typ, base+uintptr(i)*typ.elem.size, j-i, k-i)
	s.flag = v.flag & flagReadOnly
	return s
}

// Grow makes room for n more elements.
func (v Value) Grow(n int) {
	v.mustSet("Grow")
	v.must(Slice, "Grow")
	if n < 0 {
		panic("reflect.Value.Grow: negative len")
	}
	v.grow(n)
}

func (v Value) grow(n int) {
	have, need := v.Cap(), v.Len()+n
	if need <= have {
		return
	}
	next := have * 2
	if have >= 256 {
		next = have + (have+768)/4
	}
	next = max(next, need, 4)
	size := v.typ.elem.size
	at := alloc(uintptr(next) * size)
	copyMemory(at, uintptr(load64(v.at)), uintptr(v.Len())*size)
	store64(v.at, uint64(at))
	store32(v.at+12, uint32(next))
}

func Append(s Value, x ...Value) Value {
	s.must(Slice, "Append")
	r := sliceValue(s.typ, uintptr(load64(s.at)), s.Len(), s.Cap())
	r.grow(len(x))
	n := s.Len()
	r.flag = flagAddr
	r.SetLen(n + len(x))
	for i, v := range x {
		r.Index(n + i).Set(v)
	}
	r.flag = 0
	return r
}

func AppendSlice(s, t Value) Value {
	s.must(Slice, "AppendSlice")
	r := sliceValue(s.typ, uintptr(load64(s.at)), s.Len(), s.Cap())
	r.grow(t.Len())
	r.flag = flagAddr
	r.SetLen(s.Len() + t.Len())
	r.flag = 0
	Copy(r.Slice(s.Len(), r.Len()), t)
	return r
}

func Copy(to, from Value) int {
	n := min(to.Len(), from.Len())
	start := func(v Value) uintptr {
		switch v.Kind() {
		case Slice:
			return uintptr(load64(v.at))
		case String:
			return v.Pointer()
		}
		return v.at
	}
	copyMemory(start(to), start(from), uintptr(n)*to.typ.elem.size)
	return n
}

func (v Value) Clear() {
	switch v.Kind() {
	case Slice:
		zeroMemory(uintptr(load64(v.at)), uintptr(v.Len())*v.typ.elem.size)
	case Map:
		size, _ := v.typ.entry()
		mapClear(v.typ.key.id, uint32(v.word()), size)
	default:
		v.bad("Clear")
	}
}

// Comparable says if == works on the value: an interface may hold one that can't be compared.
func (v Value) Comparable() bool {
	switch v.Kind() {
	case Invalid:
		return true
	case Interface:
		return v.IsNil() || v.Elem().Comparable()
	case Array:
		for i := range v.typ.length {
			if !v.Index(i).Comparable() {
				return false
			}
		}
		return true
	case Struct:
		for i := range v.typ.fields {
			if !v.Field(i).Comparable() {
				return false
			}
		}
		return true
	}
	return v.typ.Comparable()
}

// Equal is ==.
func (v Value) Equal(u Value) bool {
	if v.Kind() == Interface {
		v = v.Elem()
	}
	if u.Kind() == Interface {
		u = u.Elem()
	}
	if !v.IsValid() || !u.IsValid() {
		return v.IsValid() == u.IsValid()
	}
	if v.typ != u.typ {
		return false
	}
	switch v.Kind() {
	case Float32, Float64:
		return v.Float() == u.Float()
	case Complex64, Complex128:
		return v.Complex() == u.Complex()
	case String:
		return v.String() == u.String()
	case Pointer:
		return v.Pointer() == u.Pointer()
	case Array:
		for i := range v.typ.length {
			if !v.Index(i).Equal(u.Index(i)) {
				return false
			}
		}
		return true
	case Struct:
		for i := range v.typ.fields {
			if !v.Field(i).Equal(u.Field(i)) {
				return false
			}
		}
		return true
	case Func, Slice, Map:
		panic("reflect.Value.Equal: values of type " + v.typ.str + " are not comparable")
	}
	return v.word() == u.word()
}

// Methods lists what Method gives.
func (v Value) Methods() iter.Seq2[Method, Value] {
	return func(yield func(Method, Value) bool) {
		for i := range v.NumMethod() {
			if !yield(v.typ.Method(i), v.Method(i)) {
				return
			}
		}
	}
}

// funcValue makes a function from its number and the handle of its environment.
func funcValue(t *rtype, number, env uint32) Value {
	at := alloc(8)
	store32(at, number)
	store32(at+4, env)
	return Value{typ: t, at: at}
}

func (v Value) known(what string) {
	if v.typ == nil {
		panic(&ValueError{"reflect.Value." + what, Invalid})
	}
}

func (v Value) NumMethod() int {
	v.known("NumMethod")
	return v.typ.NumMethod()
}

// Method gives v.M for the method with a number. See rtype.NumMethod for the ones that are there.
func (v Value) Method(i int) Value {
	v.known("Method")
	if v.Kind() == Interface {
		if v.IsNil() {
			panic("reflect: Method on nil interface value")
		}
		return v.Elem().MethodByName(v.typ.methods[i].name)
	}
	m := &v.typ.methods[i]
	if v.Kind() == Pointer {
		return funcValue(m.typ, m.value, uint32(v.word()))
	}
	at := alloc(v.typ.size)
	v.copyTo(at)
	return funcValue(m.typ, m.value, uint32(at/8))
}

func (v Value) MethodByName(name string) Value {
	v.known("MethodByName")
	for i := range v.typ.methods {
		if v.typ.methods[i].name == name {
			return v.Method(i)
		}
	}
	return v.promoted(name)
}

// promoted finds a method of an embedded field. The table has it for v itself only if the program looks for this
// name with a constant.
func (v Value) promoted(name string) Value {
	for level := []Value{v}; len(level) > 0; {
		var next, found []Value
		for _, x := range level {
			variable := x.Kind() == Pointer
			if variable {
				x = x.Elem()
			}
			if x.Kind() != Struct {
				continue
			}
			for i, f := range x.typ.fields {
				if f.name == name {
					return Value{}
				}
				if f.embedded {
					in := x.Field(i)
					if variable && in.Kind() != Pointer && in.Kind() != Interface {
						in = in.Addr()
					}
					in.flag &^= flagReadOnly
					next = append(next, in)
				}
			}
		}
		for _, x := range next {
			for i := range x.typ.methods {
				if x.typ.methods[i].name == name {
					found = append(found, x.Method(i))
				}
			}
		}
		if len(found) == 1 {
			return found[0]
		} else if len(found) > 1 {
			return Value{}
		}
		level = next
	}
	return Value{}
}

// Call calls a function.
func (v Value) Call(args []Value) []Value {
	v.must(Func, "Call")
	if v.IsNil() {
		panic("reflect: call of nil function")
	}
	t := v.typ
	if t.IsVariadic() {
		n := len(t.in) - 1
		if len(args) < n {
			panic("reflect: Call with too few input arguments")
		}
		rest := MakeSlice(t.in[n], len(args)-n, len(args)-n)
		for i, a := range args[n:] {
			rest.Index(i).Set(a)
		}
		args = append(append([]Value(nil), args[:n]...), rest)
	}
	return v.CallSlice(args)
}

// CallSlice is Call with the last arguments of a variadic function as one slice.
func (v Value) CallSlice(args []Value) []Value {
	t := v.typ
	if len(args) < len(t.in) {
		panic("reflect: Call with too few input arguments")
	}
	if len(args) > len(t.in) {
		panic("reflect: Call with too many input arguments")
	}
	in := make([]uintptr, len(args))
	for i, a := range args {
		in[i] = a.assignTo(t.in[i], "reflect.Value.Call").inMemory()
	}
	results := make([]Value, len(t.out))
	out := make([]uintptr, len(t.out))
	for i, r := range t.out {
		out[i] = alloc(r.size)
		results[i] = Value{typ: r, at: out[i]}
	}
	callFunc(t.id, v.at, in, out)
	return results
}

// Swapper gives a function that swaps two elements of a slice.
func Swapper(slice any) func(i, j int) {
	v := ValueOf(slice)
	v.must(Slice, "Swapper")
	size := v.typ.elem.size
	at, n := uintptr(load64(v.at)), uint(v.Len())
	spare := alloc(size)
	return func(i, j int) {
		if uint(i) >= n || uint(j) >= n {
			panic("reflect: slice index out of range")
		}
		a, b := at+uintptr(i)*size, at+uintptr(j)*size
		copyMemory(spare, a, size)
		copyMemory(a, b, size)
		copyMemory(b, spare, size)
	}
}
