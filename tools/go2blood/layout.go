package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Struct is a Go struct type as Blood sees it: a value type and a handle type.
type Struct struct {
	key    string
	ns     string
	name   string // the value type; the handle type is name + "Ptr"
	typ    *types.Struct
	named  *types.Named // nil for a struct without a name
	fields []Field
	size   int64
	align  int64
	laid   bool

	accessors map[string]*accessor
	accOrder  []string
	needNew   bool

	needEq     bool
	needKey    bool
	needPtrKey bool
}

type Field struct {
	name string // in Blood
	v    *types.Var
	typ  types.Type
	off  int64
	size int64
}

type accessor struct {
	typ      types.Type
	off      int64
	get, set bool
}

func (s *Struct) qualified() string { return s.ns + "." + s.name }

// structOf finds the struct of a type, or nil if the type is not a struct.
func (t *Translator) structOf(typ types.Type) *Struct {
	typ = types.Unalias(typ)
	st, ok := typ.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	key := t.prog.typeKey(typ)
	if s := t.structs[key]; s != nil {
		return s
	}
	s := &Struct{key: key, typ: st, accessors: map[string]*accessor{}}
	t.structs[key] = s
	if n, ok := typ.(*types.Named); ok {
		s.named = n
		pkg := n.Obj().Pkg()
		s.ns = namespace(pkg.Path())
		want := typeName(n.Obj())
		for a := range n.TypeArgs().Types() {
			want += "_" + t.short(a)
		}
		s.name = t.names.get(s.ns, clip(want), "type "+key)
	} else {
		s.ns = "anon"
		s.name = t.names.get(s.ns, fmt.Sprintf("S%d", len(t.structs)), "type "+key)
	}
	t.names.get(s.ns, s.name+"Ptr", "handle "+key)
	t.structOrder = append(t.structOrder, s)
	return s
}

func (t *Translator) layout(s *Struct) *Struct {
	if s.laid {
		return s
	}
	s.laid = true
	s.align = 1
	var off int64
	for i := range s.typ.NumFields() {
		v := s.typ.Field(i)
		size, align := t.sizeof(v.Type())
		if v.Embedded() || t.pointedAt[t.prog.origin(v)] {
			align = 8
		}
		name := escape(v.Name())
		if v.Name() == "_" {
			name = fmt.Sprintf("blank%d", i)
		}
		off = roundUp(off, align)
		s.fields = append(s.fields, Field{name: name, v: v, typ: v.Type(), off: off, size: size})
		off += size
		s.align = max(s.align, align)
	}
	if t.rounded[s.key] {
		s.align = 8
	}
	s.size = roundUp(off, s.align)
	return s
}

func roundUp(n, to int64) int64 { return (n + to - 1) / to * to }

// sizeof gives the size and alignment of a type, as in docs/DESIGN.md.
func (t *Translator) sizeof(typ types.Type) (size, align int64) {
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Bool, types.Int8, types.Uint8, types.UntypedBool:
			return 1, 1
		case types.Int16, types.Uint16:
			return 2, 2
		case types.Int32, types.Uint32, types.Float32, types.UntypedRune, types.UnsafePointer:
			return 4, 4
		case types.Int, types.Uint, types.Int64, types.Uint64, types.Float64, types.Uintptr, types.String,
			types.UntypedInt, types.UntypedFloat, types.UntypedString:
			return 8, 8
		case types.Complex64, types.Complex128, types.UntypedComplex:
			return 16, 8
		case types.Invalid: // in a package with errors, which are printed
			return 8, 8
		}
	case *types.Pointer, *types.Map, *types.Chan:
		return 4, 4
	case *types.Signature:
		return 8, 8
	case *types.Slice, *types.Interface:
		return 16, 8
	case *types.Array:
		size, align := t.sizeof(u.Elem())
		return size * u.Len(), align
	case *types.Struct:
		s := t.layout(t.structOf(typ))
		return s.size, s.align
	}
	panic(fmt.Sprintf("sizeof: %s", typ))
}

// typ writes a Go type in Blood.
func (t *Translator) typ(typ types.Type) string {
	switch u := types.Unalias(typ).(type) {
	case *types.Named:
		if s := t.structOf(u); s != nil {
			return s.qualified()
		}
		return t.typ(u.Underlying())
	case *types.Basic:
		switch u.Kind() {
		case types.Bool, types.UntypedBool:
			return "bool"
		case types.Int, types.UntypedInt:
			return "i64"
		case types.Int8:
			return "i8"
		case types.Int16:
			return "i16"
		case types.Int32, types.UntypedRune:
			return "i32"
		case types.Int64:
			return "i64"
		case types.Uint, types.Uint64, types.Uintptr:
			return "u64"
		case types.Uint8:
			return "u8"
		case types.Uint16:
			return "u16"
		case types.Uint32:
			return "u32"
		case types.Float32:
			return "f32"
		case types.Float64, types.UntypedFloat:
			return "f64"
		case types.String, types.UntypedString:
			return "rt.Str"
		case types.UnsafePointer:
			return "rt.Ptr<u8>"
		case types.Complex64, types.Complex128, types.UntypedComplex:
			return complexType
		}
	case *types.Pointer:
		if s := t.structOf(u.Elem()); s != nil {
			return s.qualified() + "Ptr"
		}
		return "rt.Ptr<" + t.typ(u.Elem()) + ">"
	case *types.Slice:
		return "rt.Slice<" + t.typ(u.Elem()) + ">"
	case *types.Array:
		return fmt.Sprintf("[%s; %d]", t.typ(u.Elem()), u.Len())
	case *types.Map:
		t.needKey(u.Key())
		return "rt.Map<" + t.typ(u.Key()) + ", " + t.typ(u.Elem()) + ">"
	case *types.Chan:
		return "rt.Chan<" + t.typ(u.Elem()) + ">"
	case *types.Struct:
		return t.structOf(u).qualified()
	case *types.Interface:
		return "rt.Iface"
	case *types.Signature:
		return "rt.Func"
	case *types.Tuple:
		switch u.Len() {
		case 0:
			return "()"
		case 1:
			return t.typ(u.At(0).Type())
		}
		var parts []string
		for v := range u.Variables() {
			parts = append(parts, t.typ(v.Type()))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	panic(fmt.Sprintf("typ: %T %s", typ, typ))
}

// zero writes the zero value of a type.
func (t *Translator) zero(typ types.Type) string {
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false"
		case u.Info()&types.IsInteger != 0:
			return "0" + t.typ(u)
		case u.Info()&types.IsFloat != 0:
			return "0.0" + t.typ(u)
		}
	case *types.Array:
		if u.Len() == 0 {
			return "[]"
		}
		return "[" + strings.TrimSuffix(strings.Repeat(t.zero(u.Elem())+", ", int(u.Len())), ", ") + "]"
	case *types.Tuple:
		var parts []string
		for v := range u.Variables() {
			parts = append(parts, t.zero(v.Type()))
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	return t.typ(typ) + " {}"
}

// Lengths of the arrays that can be keys of maps, see rt/array_key.blood.
var keyArrays = []int64{2, 11, 16, 20, 32}

func (t *Translator) needKey(typ types.Type) {
	if ptr, ok := typ.Underlying().(*types.Pointer); ok {
		if s := t.structOf(ptr.Elem()); s != nil {
			s.needPtrKey = true
		}
		return
	}
	if a, ok := typ.Underlying().(*types.Array); ok {
		if !slices.Contains(keyArrays, a.Len()) {
			panic(fmt.Sprintf("rt/array_key.blood needs an impl for %d elements", a.Len()))
		}
		t.needKey(a.Elem())
		return
	}

	if s := t.structOf(typ); s != nil && !s.needKey {
		s.needKey = true
		for i := range s.typ.NumFields() {
			t.needKey(s.typ.Field(i).Type())
		}
	}
}

// findPointedAt marks the struct fields and slice elements whose address the program takes. They must
// start at a multiple of 8, or a handle can't point to them.
func (t *Translator) findPointedAt(f *Func, body ast.Node) {
	info := f.Pkg.Info
	global := func(e ast.Expr) { // e is assigned or pointed to
		for {
			switch x := ast.Unparen(e).(type) {
			case *ast.Ident:
				if v, ok := info.Uses[x].(*types.Var); ok {
					t.mutated[v] = true
				}
				return
			case *ast.SelectorExpr:
				if v, ok := info.Uses[x.Sel].(*types.Var); ok && !v.IsField() {
					t.mutated[v] = true
					return
				}
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			default:
				return
			}
		}
	}
	mark := func(e ast.Expr) {
		global(e)
		for {
			e = ast.Unparen(e)
			switch x := e.(type) {
			case *ast.SelectorExpr:
				if sel := info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal {
					t.pointedAt[t.prog.origin(sel.Obj().(*types.Var))] = true
				}
				return
			case *ast.IndexExpr:
				tv := info.Types[x.X]
				if tv.Type == nil {
					return
				}
				elem := t.prog.apply(f.Subst, info.Types[x].Type)
				t.rounded[t.prog.typeKey(elem)] = true
				if _, ok := t.prog.apply(f.Subst, tv.Type).Underlying().(*types.Array); ok {
					e = x.X
					continue
				}
				return
			default:
				return
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				global(l)
			}
		case *ast.IncDecStmt:
			global(n.X)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				global(n.Key)
				if n.Value != nil {
					global(n.Value)
				}
			}
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				mark(n.X)
			}
		case *ast.SliceExpr:
			if _, ok := t.prog.apply(f.Subst, info.Types[n.X].Type).Underlying().(*types.Array); ok {
				mark(n.X)
			}
		case *ast.SelectorExpr:
			sel := info.Selections[n]
			if sel == nil || sel.Kind() != types.MethodVal {
				return true
			}
			recv := t.prog.apply(f.Subst, sel.Recv())
			if _, ptr := recv.Underlying().(*types.Pointer); ptr {
				return true
			}
			obj, _, _ := types.LookupFieldOrMethod(recv, true, sel.Obj().Pkg(), sel.Obj().Name())
			if fn, ok := obj.(*types.Func); ok {
				if _, ptr := types.Unalias(fn.Signature().Recv().Type()).(*types.Pointer); ptr {
					mark(n.X)
				}
			}
		}
		return true
	})
}
