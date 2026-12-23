package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type placeKind int

const (
	inLocal  placeKind = iota // a Blood variable or a part of one
	inStruct                  // a field of the struct that a handle points to
	inPtr                     // what an rt.Ptr points to
	inMemory                  // an address
	inSlice                   // an element of a slice
	inMap                     // an entry of a map
	isValue                   // only a value
	isBlank                   // the name _
)

// place is something that can be read, and mostly written: a variable, a field, an element.
type place struct {
	kind  placeKind
	text  string
	typ   types.Type
	base  *Struct // inStruct
	path  string  // inStruct: names of the fields, joined
	index string  // inSlice, inMap
	off   int64   // bytes after text: inStruct, inMemory
}

func (c *fn) varPlace(v *types.Var) place {
	if v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
		if c.t.static.constant[v] {
			return place{kind: isValue, text: c.t.global(v), typ: v.Type()}
		}
		if c.t.embedded[v] != nil {
			return place{kind: isValue, text: c.t.global(v) + "()", typ: v.Type()}
		}
		return c.deref(c.t.global(v), v.Type())
	}
	l := c.lookup(v)
	if l.boxed {
		return c.deref(l.name, l.typ)
	}
	return place{kind: inLocal, text: l.name, typ: l.typ}
}

// deref is the place that a pointer points to. typ is the type of that place.
func (c *fn) deref(ptr string, typ types.Type) place {
	if s := c.t.structOf(typ); s != nil {
		return place{kind: inStruct, text: ptr, typ: typ, base: s}
	}
	return place{kind: inPtr, text: ptr, typ: typ}
}

func (c *fn) place(e ast.Expr) place {
	e = ast.Unparen(e)
	if text, ok := c.hoisted[e]; ok {
		return place{kind: isValue, text: text, typ: c.typeOf(e)}
	}
	switch e := e.(type) {
	case *ast.Ident:
		if e.Name == "_" {
			return place{kind: isBlank}
		}
		if v, ok := c.info().ObjectOf(e).(*types.Var); ok {
			return c.varPlace(v)
		}
	case *ast.SelectorExpr:
		sel := c.info().Selections[e]
		if sel == nil {
			if v, ok := c.info().Uses[e.Sel].(*types.Var); ok {
				return c.varPlace(v)
			}
			break
		}
		if sel.Kind() == types.FieldVal {
			return c.follow(c.place(e.X), sel.Index())
		}
	case *ast.IndexExpr:
		return c.element(e)
	case *ast.StarExpr:
		return c.deref(c.value(e.X, true), c.typeOf(e))
	case *ast.CompositeLit:
		return place{kind: isValue, text: c.composite(e, c.typeOf(e)), typ: c.typeOf(e)}
	}
	return place{kind: isValue, text: c.value(e, true), typ: c.typeOf(e)}
}

// follow walks through fields. Pointers on the way are followed.
func (c *fn) follow(p place, index []int) place {
	for _, i := range index {
		if ptr, ok := p.typ.Underlying().(*types.Pointer); ok {
			p = c.deref(c.load(p), ptr.Elem())
		}
		p = c.field(p, i)
	}
	return p
}

func (c *fn) field(p place, i int) place {
	s := c.t.layout(c.t.structOf(p.typ))
	f := s.fields[i]
	switch p.kind {
	case inLocal, isValue:
		return place{kind: p.kind, text: paren(p.text) + "." + f.name, typ: f.typ}
	case inStruct:
		name := strings.TrimPrefix(f.name, "r#")
		if p.path != "" && !c.t.promotes(p.base, f.v, p.off+f.off) {
			name = clip(p.path + "_" + name)
		}
		return place{kind: inStruct, text: p.text, typ: f.typ, base: p.base, path: name, off: p.off + f.off}
	case inMemory:
		return place{kind: inMemory, text: p.text, typ: f.typ, off: p.off + f.off}
	case inSlice:
		return place{kind: inMemory, text: paren(p.text) + ".addr(" + p.index + ")", typ: f.typ, off: f.off}
	case inMap:
		return place{kind: isValue, text: c.load(p) + "." + f.name, typ: f.typ}
	}
	panic("field of a blank")
}

// promotes says if s.f means the field at this offset, because an embedded struct has it.
func (t *Translator) promotes(s *Struct, f *types.Var, off int64) bool {
	obj, index, _ := types.LookupFieldOrMethod(s.typOf(), true, f.Pkg(), f.Name())
	if v, ok := obj.(*types.Var); !ok || v.Origin() != f.Origin() {
		return false
	}
	at := int64(0)
	for i, k := range index {
		t.layout(s)
		at += s.fields[k].off
		if i < len(index)-1 {
			if s = t.structOf(s.fields[k].typ); s == nil {
				return false // through a pointer
			}
		}
	}
	return at == off
}

func (c *fn) element(e *ast.IndexExpr) place {
	typ := c.typeOf(e.X)
	switch u := typ.Underlying().(type) {
	case *types.Slice:
		return place{kind: inSlice, text: c.value(e.X, true), index: c.index(e.Index), typ: u.Elem()}
	case *types.Map:
		return place{kind: inMap, text: c.value(e.X, true), index: c.slot(e.Index, u.Key()), typ: u.Elem()}
	case *types.Basic:
		return place{kind: isValue, text: paren(c.value(e.X, true)) + ".at(" + c.index(e.Index) + ")", typ: types.Typ[types.Byte]}
	case *types.Pointer:
		arr := u.Elem().Underlying().(*types.Array)
		return c.arrayElement(c.deref(c.value(e.X, true), u.Elem()), arr, e.Index)
	case *types.Array:
		return c.arrayElement(c.place(e.X), u, e.Index)
	}
	panic(fmt.Sprintf("element of %s", typ))
}

func (c *fn) arrayElement(p place, arr *types.Array, index ast.Expr) place {
	if p.kind == inLocal || p.kind == isValue || p.kind == inMap {
		i := ""
		if v := c.constOf(index); v != nil {
			i = v.ExactString()
		} else {
			i = fmt.Sprintf("rt.index(%s, %d)", c.index(index), arr.Len())
		}
		if c.pinning && !simple(i) {
			name := c.tempName()
			c.pre = append(c.pre, "let "+name+" = "+i)
			i = name
		}
		if p.kind == inMap {
			p = place{kind: isValue, text: c.load(p)}
		}
		return place{kind: p.kind, text: paren(p.text) + "[" + i + "]", typ: arr.Elem()}
	}
	size, _ := c.t.sizeof(arr.Elem())
	addr := c.address(p)
	if v := c.constOf(index); v != nil {
		n, _ := strconv.ParseInt(v.ExactString(), 10, 64)
		return place{kind: inMemory, text: addr, typ: arr.Elem(), off: p.offset() + n*size}
	}
	return place{kind: inMemory, text: fmt.Sprintf("%s + rt.index(%s, %d) * %d", addr, c.index(index), arr.Len(), size), typ: arr.Elem(), off: p.offset()}
}

// index writes an index as an int.
func (c *fn) index(e ast.Expr) string {
	if v := c.constOf(e); v != nil {
		if ref, ok := c.constRef(e, types.Typ[types.Int]); ok {
			return ref
		}
		return c.constText(v, types.Typ[types.Int], false)
	}
	return convertNumber(c.expr(e), c.t.typ(c.typeOf(e)), "i64")
}

// address writes where a place in memory begins, without the constant offset.
func (c *fn) address(p place) string {
	switch p.kind {
	case inStruct, inPtr:
		return "rt.addr(" + paren(p.text) + ".h)"
	case inMemory:
		return p.text
	case inSlice:
		return paren(p.text) + ".addr(" + p.index + ")"
	}
	panic("no address")
}

func (p place) offset() int64 {
	if p.kind == inStruct || p.kind == inMemory {
		return p.off
	}
	return 0
}

func (p place) inHeap() bool {
	return p.kind == inStruct || p.kind == inPtr || p.kind == inMemory || p.kind == inSlice
}

func plus(text string, off int64) string {
	if off == 0 {
		return text
	}
	return fmt.Sprintf("%s + %d", text, off)
}

func (s *Struct) accessor(p place) *accessor {
	a := s.accessors[p.path]
	if a == nil {
		a = &accessor{typ: p.typ, off: p.off}
		s.accessors[p.path] = a
		s.accOrder = append(s.accOrder, p.path)
	}
	return a
}

func (c *fn) load(p place) string {
	switch p.kind {
	case inLocal, isValue:
		return p.text
	case inStruct:
		if p.path == "" {
			p.base.needNew = true
			return paren(p.text) + ".get_()"
		}
		p.base.accessor(p).get = true
		return c.accessorCall(p, escape(p.path), "")
	case inPtr:
		return paren(p.text) + ".get()"
	case inMemory:
		return fmt.Sprintf("rt.load<%s>(%s)", c.t.typ(p.typ), plus(p.text, p.off))
	case inSlice:
		return paren(p.text) + ".at(" + p.index + ")"
	case inMap:
		return paren(p.text) + ".get(" + p.index + ")"
	}
	panic("load of a blank")
}

func (c *fn) accessorCall(p place, name, arg string) string {
	if ambiguousMethods[name] || looksLikeType(p.text, name) {
		if arg != "" {
			arg = ", " + arg
		}
		return fmt.Sprintf("%sPtr.%s(%s%s)", p.base.qualified(), name, p.text, arg)
	}
	return fmt.Sprintf("%s.%s(%s)", paren(p.text), name, arg)
}

// looksLikeType says if Blood reads "text.name(" as a function of a type: a package variable and a
// field, both with a capital letter.
func looksLikeType(text, name string) bool {
	i := strings.LastIndexByte(text, '.')
	return i >= 0 && simple(text) && unicode.IsUpper(rune(text[i+1])) && unicode.IsUpper(rune(name[0]))
}

func (c *fn) store(p place, value string) string {
	switch p.kind {
	case isBlank:
		return "let _ = " + value
	case inLocal:
		return p.text + " = " + value
	case inStruct:
		if p.path == "" {
			p.base.needNew = true
			return paren(p.text) + ".set_(" + value + ")"
		}
		p.base.accessor(p).set = true
		return c.accessorCall(p, "set_"+p.path, value)
	case inPtr:
		return paren(p.text) + ".set(" + value + ")"
	case inMemory:
		return fmt.Sprintf("rt.store<%s>(%s, %s)", c.t.typ(p.typ), plus(p.text, p.off), value)
	case inSlice:
		return paren(p.text) + ".set(" + p.index + ", " + value + ")"
	case inMap:
		return paren(p.text) + ".set(" + p.index + ", " + value + ")"
	}
	panic("store to a value")
}

// addressOf writes a pointer to a place.
func (c *fn) addressOf(p place, pos token.Pos) string {
	ptr := c.t.typ(types.NewPointer(p.typ))
	switch p.kind {
	case inStruct:
		if p.path == "" {
			return p.text
		}
		if !c.checkAligned(p.off) {
			return fmt.Sprintf("%s { h: rt.handle(rt.addr(%s.h) + %d) }", ptr, paren(p.text), p.off) // panics
		}
		return fmt.Sprintf("%s { h: %s.h + %d }", ptr, paren(p.text), p.off/8)
	case inPtr:
		return p.text
	case inMemory:
		c.checkAligned(p.off)
		return fmt.Sprintf("%s { h: rt.handle(%s) }", ptr, plus(p.text, p.off))
	case inSlice:
		size, _ := c.t.sizeof(p.typ)
		c.checkAligned(size)
		return fmt.Sprintf("%s { h: rt.handle(%s.addr(%s)) }", ptr, paren(p.text), p.index)
	case isValue: // a value that has no place gets one: a method with a pointer receiver on a result
		return c.boxed(p.text, p.typ)
	}
	panic(fmt.Sprintf("%s: address of a local variable", c.t.prog.Fset.Position(pos)))
}

// checkAligned counts the addresses that a handle may not be able to hold. The runtime panics there.
func (c *fn) checkAligned(off int64) bool {
	if off%8 != 0 {
		c.t.unaligned++
	}
	return off%8 == 0
}

// root is the variable that a text starts with: x of x.f[1].
func root(text string) string {
	if i := strings.IndexAny(text, ".["); i > 0 {
		return text[:i]
	}
	return text
}

// simple says that a text can be written twice: a name, or a constant.
func simple(text string) bool {
	return !strings.ContainsAny(text, "({[ ")
}

// pin finds the place of e and evaluates what it needs once, so that it can be read and written. The places
// in moved change before this one is used.
func (c *fn) pin(e ast.Expr, moved ...ast.Expr) place {
	c.pinning = true
	p := c.place(e)
	c.pinning = false
	var changed []string // local variables
	for _, e := range moved {
		if v := c.baseVar(e); v != nil && v.Name() != "_" && c.isNew(e) == nil && (v.Pkg() == nil || v.Parent() != v.Pkg().Scope()) {
			changed = append(changed, c.lookup(v).name)
		}
	}
	changes := func(text string) bool { return slices.Contains(changed, root(text)) }
	once := func(text string) string {
		if text == "" || simple(text) && !changes(text) {
			return text
		}
		name := c.tempName()
		c.pre = append(c.pre, "let "+name+" = "+text)
		return name
	}
	switch p.kind {
	case inStruct, inPtr, inMemory:
		p.text = once(p.text)
	case inSlice, inMap:
		p.text = once(p.text)
		if _, err := strconv.ParseInt(p.index, 0, 64); err != nil {
			p.index = once(p.index)
		}
	}
	return p
}
