// Package reflect replaces Go's. It reads a table of types that the translator writes (rtti.go), and
// values by their address in the heap.
package reflect

import (
	"iter"
)

// rtype describes one type. The translator fills it by the names of the fields.
type rtype struct {
	str     string // as %T prints it
	name    string // "" for a type without a name
	pkgPath string
	fields  []field
	methods []method
	in, out []*rtype
	impls   []uint32 // of an interface: the numbers of the types that implement it, in order
	size    uintptr
	length  int    // of an array
	id      uint32 // the number of the type in an interface value
	elem    *rtype
	key     *rtype
	ptrTo   *rtype // *T, if the program has it
	sliceOf *rtype // []T, if the program has it
	kind    uint8
	align   uint8
	dir     uint8 // of a channel
	flags   uint8
}

const (
	typeComparable = 1 << iota
	typeVariadic
)

type field struct {
	name     string
	pkgPath  string // "" for an exported field
	tag      string
	typ      *rtype
	embedded bool
	off      uintptr
}

// method is a method of an interface, or one that the program finds by its name.
type method struct {
	name    string
	pkgPath string // "" for an exported method
	typ     *rtype // without the receiver. nil in an interface whose methods nobody asks for
	full    *rtype // with the receiver as the first parameter. nil in an interface
	value   uint32 // the number of the function x.M, and of T.M
	expr    uint32
}

// types has the type with number n at n-1. The translator sets it.
var types []rtype

// made are the pointer and slice types that no Go code mentions. They have the numbers after types.
var (
	made     []*rtype
	makeLock uint32
)

func typeAt(number uint32) *rtype {
	if int(number) <= len(types) {
		return &types[number-1]
	}
	return made[int(number)-len(types)-1]
}

// Type is the representation of a Go type.
type Type interface {
	Align() int
	FieldAlign() int
	Method(int) Method
	Methods() iter.Seq[Method]
	MethodByName(string) (Method, bool)
	NumMethod() int
	Name() string
	PkgPath() string
	Size() uintptr
	String() string
	Kind() Kind
	Implements(u Type) bool
	AssignableTo(u Type) bool
	ConvertibleTo(u Type) bool
	Comparable() bool
	Bits() int
	ChanDir() ChanDir
	IsVariadic() bool
	Elem() Type
	Field(i int) StructField
	Fields() iter.Seq[StructField]
	FieldByIndex(index []int) StructField
	FieldByName(name string) (StructField, bool)
	FieldByNameFunc(match func(string) bool) (StructField, bool)
	In(i int) Type
	Ins() iter.Seq[Type]
	Key() Type
	Len() int
	NumField() int
	NumIn() int
	NumOut() int
	Out(i int) Type
	Outs() iter.Seq[Type]
	OverflowComplex(x complex128) bool
	OverflowFloat(x float64) bool
	OverflowInt(x int64) bool
	OverflowUint(x uint64) bool
	CanSeq() bool
	CanSeq2() bool

	common() *rtype
}

// Kind is the kind of a type.
type Kind uint

const (
	Invalid Kind = iota
	Bool
	Int
	Int8
	Int16
	Int32
	Int64
	Uint
	Uint8
	Uint16
	Uint32
	Uint64
	Uintptr
	Float32
	Float64
	Complex64
	Complex128
	Array
	Chan
	Func
	Interface
	Map
	Pointer
	Slice
	String
	Struct
	UnsafePointer
)

const Ptr = Pointer

var kindNames = [...]string{
	"invalid", "bool", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64",
	"uintptr", "float32", "float64", "complex64", "complex128", "array", "chan", "func", "interface", "map", "ptr",
	"slice", "string", "struct", "unsafe.Pointer",
}

func (k Kind) String() string {
	if k < Kind(len(kindNames)) {
		return kindNames[k]
	}
	return "kind" + itoa(int(k))
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// ChanDir is the direction of a channel type.
type ChanDir int

const (
	RecvDir ChanDir = 1 << iota
	SendDir
	BothDir = RecvDir | SendDir
)

func (d ChanDir) String() string {
	switch d {
	case SendDir:
		return "chan<-"
	case RecvDir:
		return "<-chan"
	case BothDir:
		return "chan"
	}
	return "ChanDir" + itoa(int(d))
}

// Method is a method of a type.
type Method struct {
	Name    string
	PkgPath string
	Type    Type
	Func    Value
	Index   int
}

func (m Method) IsExported() bool { return m.PkgPath == "" }

// StructField is one field of a struct.
type StructField struct {
	Name      string
	PkgPath   string
	Type      Type
	Tag       StructTag
	Offset    uintptr
	Index     []int
	Anonymous bool
}

func (f StructField) IsExported() bool { return f.PkgPath == "" }

// StructTag is the text after a field.
type StructTag string

func (tag StructTag) Get(key string) string {
	v, _ := tag.Lookup(key)
	return v
}

// Lookup finds the value of key in a tag such as `json:"name,omitempty" xml:"x"`.
func (tag StructTag) Lookup(key string) (value string, ok bool) {
	for tag != "" {
		i := 0
		for i < len(tag) && tag[i] == ' ' {
			i++
		}
		tag = tag[i:]
		if tag == "" {
			break
		}
		i = 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(tag) || tag[i] != ':' || tag[i+1] != '"' {
			break
		}
		name := string(tag[:i])
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			break
		}
		quoted := string(tag[1:i])
		tag = tag[i+1:]
		if key == name {
			return unquote(quoted), true
		}
	}
	return "", false
}

// unquote knows the escapes that occur in tags.
func unquote(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && i+1 < len(s) {
			i++
			switch c = s[i]; c {
			case 'n':
				c = '\n'
			case 't':
				c = '\t'
			case 'r':
				c = '\r'
			}
		}
		b = append(b, c)
	}
	return string(b)
}

// TypeOf gives the dynamic type of i, or nil.
func TypeOf(i any) Type {
	if i == nil {
		return nil
	}
	return typeAt(ifaceType(i))
}

// TypeFor gives the type T.
func TypeFor[T any]() Type { return TypeOf((*T)(nil)).Elem() }

func toType(t *rtype) Type {
	if t == nil {
		return nil
	}
	return t
}

func (t *rtype) common() *rtype   { return t }
func (t *rtype) String() string   { return t.str }
func (t *rtype) Name() string     { return t.name }
func (t *rtype) PkgPath() string  { return t.pkgPath }
func (t *rtype) Size() uintptr    { return t.size }
func (t *rtype) Kind() Kind       { return Kind(t.kind) }
func (t *rtype) Align() int       { return int(t.align) }
func (t *rtype) FieldAlign() int  { return int(t.align) }
func (t *rtype) Comparable() bool { return t.flags&typeComparable != 0 }
func (t *rtype) Implements(u Type) bool {
	if u == nil {
		panic("reflect: nil type passed to Type.Implements")
	}
	if u.Kind() != Interface {
		panic("reflect: non-interface type passed to Type.Implements")
	}
	return implements(u.common(), t)
}

func implements(i, t *rtype) bool {
	if len(i.methods) == 0 {
		return true
	}
	low, high := 0, len(i.impls)
	for low < high {
		mid := (low + high) / 2
		if i.impls[mid] < t.id {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return low < len(i.impls) && i.impls[low] == t.id
}

func (t *rtype) AssignableTo(u Type) bool {
	if u == nil {
		panic("reflect: nil type passed to Type.AssignableTo")
	}
	return assignable(u.common(), t)
}

func assignable(to, from *rtype) bool {
	if to == from {
		return true
	}
	if to.Kind() == Interface {
		return implements(to, from)
	}
	return (to.name == "" || from.name == "") && to.kind == from.kind && sameUnderlying(to, from, true)
}

// sameUnderlying says if two types have the same structure. Types without a name are the same only
// if they are the same entry of the table.
func sameUnderlying(a, b *rtype, tags bool) bool {
	if a == b {
		return true
	}
	if a.kind != b.kind {
		return false
	}
	switch a.Kind() {
	case Pointer, Slice:
		return a.elem == b.elem
	case Array:
		return a.elem == b.elem && a.length == b.length
	case Chan:
		return a.elem == b.elem && a.dir == b.dir
	case Map:
		return a.elem == b.elem && a.key == b.key
	case Func:
		if len(a.in) != len(b.in) || len(a.out) != len(b.out) || a.IsVariadic() != b.IsVariadic() {
			return false
		}
		for i, t := range a.in {
			if t != b.in[i] {
				return false
			}
		}
		for i, t := range a.out {
			if t != b.out[i] {
				return false
			}
		}
		return true
	case Interface:
		return len(a.methods) == len(b.methods) && implements(a, b) && implements(b, a)
	case Struct:
		if len(a.fields) != len(b.fields) {
			return false
		}
		for i := range a.fields {
			f, g := &a.fields[i], &b.fields[i]
			if f.name != g.name || f.pkgPath != g.pkgPath || f.typ != g.typ || f.embedded != g.embedded || tags && f.tag != g.tag {
				return false
			}
		}
		return true
	}
	return true
}

func (t *rtype) Bits() int {
	if k := t.Kind(); k < Int || k > Complex128 {
		panic("reflect: Bits of non-arithmetic Type " + t.str)
	}
	switch t.Kind() {
	case Complex64:
		return 64
	}
	return int(t.size) * 8
}

func (t *rtype) ChanDir() ChanDir {
	t.must(Chan, "ChanDir")
	return ChanDir(t.dir)
}

func (t *rtype) IsVariadic() bool {
	t.must(Func, "IsVariadic")
	return t.flags&typeVariadic != 0
}

func (t *rtype) must(k Kind, what string) {
	if t.Kind() != k {
		panic("reflect: " + what + " of non-" + k.String() + " type " + t.str)
	}
}

func (t *rtype) Elem() Type {
	if t.elem == nil {
		panic("reflect: Elem of invalid type " + t.str)
	}
	return t.elem
}

func (t *rtype) Key() Type {
	t.must(Map, "Key")
	return t.key
}

func (t *rtype) Len() int {
	t.must(Array, "Len")
	return t.length
}

func (t *rtype) NumField() int {
	t.must(Struct, "NumField")
	return len(t.fields)
}

func (t *rtype) Field(i int) StructField {
	t.must(Struct, "Field")
	if i < 0 || i >= len(t.fields) {
		panic("reflect: Field index out of bounds")
	}
	f := &t.fields[i]
	return StructField{Name: f.name, PkgPath: f.pkgPath, Type: f.typ, Tag: StructTag(f.tag), Offset: f.off, Index: []int{i}, Anonymous: f.embedded}
}

func (t *rtype) Fields() iter.Seq[StructField] {
	return func(yield func(StructField) bool) {
		for i := range t.NumField() {
			if !yield(t.Field(i)) {
				return
			}
		}
	}
}

func (t *rtype) FieldByIndex(index []int) StructField {
	var f StructField
	var at Type = t
	for i, x := range index {
		if i > 0 && at.Kind() == Pointer && at.Elem().Kind() == Struct {
			at = at.Elem()
		}
		f = at.Field(x)
		at = f.Type
	}
	return f
}

func (t *rtype) FieldByName(name string) (StructField, bool) {
	t.must(Struct, "FieldByName")
	embedded := false
	for i := range t.fields {
		if t.fields[i].name == name {
			return t.Field(i), true
		}
		embedded = embedded || t.fields[i].embedded
	}
	if !embedded {
		return StructField{}, false
	}
	return t.FieldByNameFunc(func(s string) bool { return s == name })
}

// scan is a struct that the search for a field looks into.
type scan struct {
	typ   *rtype
	index []int
}

// FieldByNameFunc looks through the embedded structs level by level. Two matches on one level hide
// each other, as in Go.
func (t *rtype) FieldByNameFunc(match func(string) bool) (result StructField, ok bool) {
	t.must(Struct, "FieldByNameFunc")
	next := []scan{{typ: t}}
	visited := map[*rtype]bool{}
	var count map[*rtype]int
	for len(next) > 0 {
		current := next
		next = nil
		last := count
		count = map[*rtype]int{}
		for _, s := range current {
			if visited[s.typ] {
				continue
			}
			visited[s.typ] = true
			for i := range s.typ.fields {
				f := &s.typ.fields[i]
				var inner *rtype
				if f.embedded {
					inner = f.typ
					if inner.Kind() == Pointer {
						inner = inner.elem
					}
				}
				if match(f.name) {
					if last[s.typ] > 1 || ok {
						return StructField{}, false
					}
					result = s.typ.Field(i)
					result.Index = append(append([]int(nil), s.index...), i)
					ok = true
					continue
				}
				if ok || inner == nil || inner.Kind() != Struct {
					continue
				}
				if count[inner] > 0 {
					count[inner] = 2
					continue
				}
				count[inner] = 1
				if last[s.typ] > 1 {
					count[inner] = 2
				}
				next = append(next, scan{typ: inner, index: append(append([]int(nil), s.index...), i)})
			}
		}
		if ok {
			break
		}
	}
	return result, ok
}

func (t *rtype) NumIn() int {
	t.must(Func, "NumIn")
	return len(t.in)
}

func (t *rtype) NumOut() int {
	t.must(Func, "NumOut")
	return len(t.out)
}

func (t *rtype) In(i int) Type {
	t.must(Func, "In")
	return t.in[i]
}

func (t *rtype) Out(i int) Type {
	t.must(Func, "Out")
	return t.out[i]
}

func (t *rtype) Ins() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		for i := range t.NumIn() {
			if !yield(t.in[i]) {
				return
			}
		}
	}
}

func (t *rtype) Outs() iter.Seq[Type] {
	return func(yield func(Type) bool) {
		for i := range t.NumOut() {
			if !yield(t.out[i]) {
				return
			}
		}
	}
}

// NumMethod counts the exported methods. For a type that is not an interface, the table only has the
// methods that the program looks up by name.
func (t *rtype) NumMethod() int { return len(t.methods) }

func (t *rtype) Method(i int) Method {
	if i < 0 || i >= len(t.methods) {
		panic("reflect: Method index out of range")
	}
	m := &t.methods[i]
	if m.full == nil {
		return Method{Name: m.name, PkgPath: m.pkgPath, Type: toType(m.typ), Index: i}
	}
	return Method{Name: m.name, Type: m.full, Func: funcValue(m.full, m.expr, 0), Index: i}
}

func (t *rtype) Methods() iter.Seq[Method] {
	return func(yield func(Method) bool) {
		for i := range t.NumMethod() {
			if !yield(t.Method(i)) {
				return
			}
		}
	}
}

func (t *rtype) MethodByName(name string) (Method, bool) {
	for i := range t.NumMethod() {
		if t.methods[i].name == name {
			return t.Method(i), true
		}
	}
	in := t
	if t.Kind() == Pointer {
		in = t.elem
	}
	for _, f := range in.fields {
		if f.embedded {
			if _, ok := f.typ.MethodByName(name); ok {
				panic("reflect: " + t.str + " has " + name + " from an embedded field. Only a constant name finds it")
			}
		}
	}
	return Method{}, false
}

func (t *rtype) OverflowComplex(x complex128) bool {
	return t.Kind() == Complex64 && (overflowFloat32(real(x)) || overflowFloat32(imag(x)))
}

func (t *rtype) OverflowFloat(x float64) bool { return t.Kind() == Float32 && overflowFloat32(x) }

func (t *rtype) OverflowInt(x int64) bool {
	bits := t.size * 8
	return x != x<<(64-bits)>>(64-bits)
}

func (t *rtype) OverflowUint(x uint64) bool {
	bits := t.size * 8
	return x != x<<(64-bits)>>(64-bits)
}

func (t *rtype) CanSeq() bool {
	switch t.Kind() {
	case Int8, Int16, Int32, Int64, Int, Uint8, Uint16, Uint32, Uint64, Uint, Uintptr, Array, Slice, Chan, String, Map:
		return true
	case Func:
		return len(t.in) == 1 && len(t.out) == 0 && isYield(t.in[0], 1)
	case Pointer:
		return t.elem.Kind() == Array
	}
	return false
}

func (t *rtype) CanSeq2() bool {
	switch t.Kind() {
	case Array, Slice, String, Map:
		return true
	case Func:
		return len(t.in) == 1 && len(t.out) == 0 && isYield(t.in[0], 2)
	case Pointer:
		return t.elem.Kind() == Array
	}
	return false
}

func isYield(t *rtype, params int) bool {
	return t.Kind() == Func && len(t.in) == params && len(t.out) == 1 && t.out[0].Kind() == Bool
}

// PointerTo gives *T.
func PointerTo(t Type) Type { return pointerTo(t.common()) }

// PtrTo is the old name of PointerTo.
func PtrTo(t Type) Type { return PointerTo(t) }

func pointerTo(t *rtype) *rtype {
	if t.ptrTo == nil {
		lock(&makeLock)
		if t.ptrTo == nil {
			t.ptrTo = addType(&rtype{str: "*" + t.str, size: 4, align: 4, kind: uint8(Pointer), elem: t, flags: typeComparable})
		}
		unlock(&makeLock)
	}
	return t.ptrTo
}

// SliceOf gives []T.
func SliceOf(t Type) Type {
	e := t.common()
	if e.sliceOf == nil {
		lock(&makeLock)
		if e.sliceOf == nil {
			e.sliceOf = addType(&rtype{str: "[]" + e.str, size: 16, align: 8, kind: uint8(Slice), elem: e})
		}
		unlock(&makeLock)
	}
	return e.sliceOf
}

func addType(t *rtype) *rtype {
	made = append(made, t)
	t.id = uint32(len(types) + len(made))
	return t
}

// MapOf gives map[K]V. The operations on maps are generated code, so the program must have the type.
func MapOf(key, elem Type) Type {
	for i := range types {
		if t := &types[i]; t.Kind() == Map && t.name == "" && t.key == key.common() && t.elem == elem.common() {
			return t
		}
	}
	panic("reflect.MapOf: the program has no type map[" + key.String() + "]" + elem.String())
}

// VisibleFields lists the fields of a struct and the ones that embedded structs add.
func VisibleFields(t Type) []StructField {
	if t == nil {
		panic("reflect: VisibleFields(nil)")
	}
	if t.Kind() != Struct {
		panic("reflect.VisibleFields of non-struct type")
	}
	w := &fieldsWalker{byName: map[string]int{}, visiting: map[Type]bool{}}
	w.walk(t)
	j := 0
	for i := range w.fields {
		if f := &w.fields[i]; f.Name != "" {
			if i != j {
				w.fields[j] = *f
			}
			j++
		}
	}
	return w.fields[:j]
}

type fieldsWalker struct {
	byName   map[string]int
	visiting map[Type]bool
	fields   []StructField
	index    []int
}

// walk is Go's: a field without a name in the list was hidden by another one.
func (w *fieldsWalker) walk(t Type) {
	if w.visiting[t] {
		return
	}
	w.visiting[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		w.index = append(w.index, i)
		add := true
		if at, ok := w.byName[f.Name]; ok {
			old := w.fields[at]
			if len(w.index) == len(old.Index) {
				w.fields[at].Name = ""
				add = false
			} else if len(w.index) > len(old.Index) {
				add = false
			} else {
				w.fields[at].Name = ""
			}
		}
		if add {
			f.Index = append([]int(nil), w.index...)
			w.byName[f.Name] = len(w.fields)
			w.fields = append(w.fields, f)
		}
		if f.Anonymous {
			inner := f.Type
			if inner.Kind() == Pointer {
				inner = inner.Elem()
			}
			if inner.Kind() == Struct {
				w.walk(inner)
			}
		}
		w.index = w.index[:len(w.index)-1]
	}
	delete(w.visiting, t)
}

// StructOf can't work: the code for a new type would have to be written now. go-cmp has it in SortMaps.
func StructOf(fields []StructField) Type { panic("reflect.StructOf: not supported") }
