package main

import (
	"fmt"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// Type descriptions for package reflect. Its table (the variable reflect.types) gets one entry for
// each type in an interface, and for each type that such a type mentions. The entries are constant
// data. A program that does not reach the table has none of this.

// parts lists the types that a description of typ mentions.
func parts(typ types.Type) []types.Type {
	var list []types.Type
	vars := func(t *types.Tuple) {
		for v := range t.Variables() {
			list = append(list, v.Type())
		}
	}
	switch u := typ.Underlying().(type) {
	case *types.Pointer:
		list = append(list, u.Elem())
	case *types.Slice:
		list = append(list, u.Elem())
	case *types.Array:
		list = append(list, u.Elem())
	case *types.Chan:
		list = append(list, u.Elem())
	case *types.Map:
		list = append(list, u.Key(), u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			list = append(list, f.Type())
		}
	case *types.Signature:
		vars(u.Params())
		vars(u.Results())
	case *types.Tuple:
		vars(u)
	}
	return list
}

// isGeneric says if typ is the name of a generic type or function alone, which is no type of a value.
func isGeneric(typ types.Type) bool {
	switch t := typ.(type) {
	case *types.Named:
		return t.TypeParams().Len() > t.TypeArgs().Len()
	case *types.Signature:
		return t.TypeParams().Len() > 0 || t.RecvTypeParams().Len() > 0
	case *types.TypeParam:
		return true
	}
	return false
}

// hasMethods says if a pointer to typ has methods, so that an interface may hold one.
func hasMethods(typ types.Type) bool {
	switch typ.Underlying().(type) {
	case *types.Interface, *types.Pointer:
		return false
	}
	return types.NewMethodSet(types.NewPointer(typ)).Len() > 0
}

// alignForReflection lets pointers reach what packages for JSON take the address of: the parts of a
// struct or slice whose type has methods on its pointer, such as UnmarshalJSON, and fields with a tag
// for JSON.
func (t *Translator) alignForReflection() {
	if t.reach.typeTable == nil {
		return
	}
	onPointer := func(typ types.Type) bool {
		return hasMethods(typ) && types.NewMethodSet(types.NewPointer(typ)).Len() > types.NewMethodSet(typ).Len()
	}
	for _, typ := range t.reach.seenOrder {
		st, ok := typ.Underlying().(*types.Struct)
		if !ok {
			continue
		}
		if onPointer(typ) {
			t.rounded[t.prog.typeKey(typ)] = true
		}
		for i := range st.NumFields() {
			f := st.Field(i)
			if onPointer(f.Type()) || strings.Contains(st.Tag(i), `json:"`) {
				t.pointedAt[t.prog.origin(f)] = true
			}
		}
	}
}

// describeTypes numbers all types that a description needs. It runs when all functions are written and
// before the code that chooses by type.
func (t *Translator) describeTypes() {
	if t.reach.typeTable == nil {
		return
	}
	mapOf := t.reach.Funcs["reflect.MapOf"] != nil
	methods := t.listsMethods()
	for n := 0; n < len(t.typeList); n++ { // describing one can number others
		typ := t.typeList[n]
		for _, p := range parts(typ) {
			t.typeID(p)
		}
		if hasMethods(typ) {
			t.typeID(types.NewPointer(typ))
		}
		if methods {
			t.numberMethods(typ)
		}
		if m, ok := typ.(*types.Map); ok && mapOf { // encoding/json makes a set of the keys
			t.typeID(types.NewMap(m.Key(), types.NewStruct(nil, nil)))
		}
	}
	t.writeTypeTable()
	t.emitMaps()
	t.emitCalls()
}

// record is a struct of package reflect in the constant data. Its fields are set by name.
type record struct {
	s  *static
	st *Struct
	at int64
}

func (r record) offset(field string) (at, size int64) {
	for _, f := range r.st.fields {
		if f.v.Name() == field {
			return r.at + f.off, f.size
		}
	}
	panic("reflect: no field " + field)
}

func (r record) number(field string, v uint64) {
	at, size := r.offset(field)
	r.s.put(at, size, v)
}

func (r record) text(field, v string) {
	if at, _ := r.offset(field); v != "" {
		r.s.relocs = append(r.s.relocs, reloc{at: at, kind: relText, text: v})
		r.s.addText(v)
	}
}

func (r record) pointer(field string, target int64) {
	at, _ := r.offset(field)
	r.s.relocs = append(r.s.relocs, reloc{at: at, kind: relHandle, target: target})
}

// slice makes room for n elements and gives the address of the first one.
func (r record) slice(field string, n int, size int64) int64 {
	if n == 0 {
		return 0
	}
	at, _ := r.offset(field)
	return r.s.sliceAt(at, n, size)
}

func (s *static) sliceAt(at int64, n int, size int64) int64 {
	block := s.alloc(int64(n) * size)
	s.relocs = append(s.relocs, reloc{at: at, kind: relAddr, target: block})
	s.put(at+8, 4, uint64(n))
	s.put(at+12, 4, uint64(n))
	return block
}

func (t *Translator) writeTypeTable() {
	s := t.static
	pkg := t.reach.typeTable.Pkg()
	layout := func(name string) *Struct { return t.layout(t.structOf(pkg.Scope().Lookup(name).Type())) }
	entry, field, method := layout("rtype"), layout("field"), layout("method")

	methods := t.listsMethods()
	head := s.alloc(16)
	table := s.sliceAt(head, len(t.typeList), entry.size)
	s.vars[t.reach.typeTable] = head
	place := func(typ types.Type) int64 { return table + int64(t.typeID(typ)-1)*entry.size }
	implementers := t.implementedBy()

	count := len(t.typeList)
	for n, typ := range t.typeList {
		r := record{s, entry, table + int64(n)*entry.size}
		size, align := t.sizeof(typ)
		r.text("str", typeString(typ))
		r.number("size", uint64(size))
		r.number("align", uint64(align))
		r.number("id", uint64(n+1))
		r.number("kind", uint64(kindOf(typ)))
		flags := uint64(0)
		if types.Comparable(typ) {
			flags |= 1
		}
		if name, path := nameAndPath(typ); name != "" {
			r.text("name", name)
			r.text("pkgPath", path)
		}
		key := t.prog.typeKey(typ)
		if id := t.typeIDs["*"+key]; id != 0 {
			r.pointer("ptrTo", table+int64(id-1)*entry.size)
		}
		if id := t.typeIDs["[]"+key]; id != 0 {
			r.pointer("sliceOf", table+int64(id-1)*entry.size)
		}
		list := func(name string, vars *types.Tuple) {
			block := r.slice(name, vars.Len(), 4)
			for i := range vars.Len() {
				s.relocs = append(s.relocs, reloc{at: block + int64(i)*4, kind: relHandle, target: place(vars.At(i).Type())})
			}
		}
		switch u := typ.Underlying().(type) {
		case *types.Pointer:
			r.pointer("elem", place(u.Elem()))
		case *types.Slice:
			r.pointer("elem", place(u.Elem()))
		case *types.Array:
			r.pointer("elem", place(u.Elem()))
			r.number("length", uint64(u.Len()))
		case *types.Chan:
			r.pointer("elem", place(u.Elem()))
			r.number("dir", [...]uint64{types.SendRecv: 3, types.SendOnly: 2, types.RecvOnly: 1}[u.Dir()])
		case *types.Map:
			r.pointer("elem", place(u.Elem()))
			r.pointer("key", place(u.Key()))
		case *types.Signature:
			list("in", u.Params())
			list("out", u.Results())
			if u.Variadic() {
				flags |= 2
			}
		case *types.Struct:
			st := t.layout(t.structOf(typ))
			block := r.slice("fields", len(st.fields), field.size)
			for i, f := range st.fields {
				x := record{s, field, block + int64(i)*field.size}
				x.text("name", f.v.Name())
				if !f.v.Exported() {
					x.text("pkgPath", packagePath(f.v.Pkg()))
				}
				x.text("tag", u.Tag(i))
				x.pointer("typ", place(f.typ))
				x.number("off", uint64(f.off))
				if f.v.Embedded() {
					x.number("embedded", 1)
				}
			}
		case *types.Interface:
			block := r.slice("methods", u.NumMethods(), method.size)
			for i := range u.NumMethods() {
				x := record{s, method, block + int64(i)*method.size}
				x.text("name", u.Method(i).Name())
				if !u.Method(i).Exported() {
					x.text("pkgPath", packagePath(u.Method(i).Pkg()))
				}
				if methods {
					value, _ := bound(typ, u.Method(i))
					x.pointer("typ", place(value))
				}
			}
			ids := implementers[n+1]
			block = r.slice("impls", len(ids), 4)
			for i, id := range ids {
				s.put(block+int64(i)*4, 4, uint64(id))
			}
		}
		if found := slices.DeleteFunc(t.reach.methodsByName(typ), func(m *types.Func) bool { return !t.calls(typ, m) }); methods {
			block := r.slice("methods", len(found), method.size)
			for i, m := range found {
				x := record{s, method, block + int64(i)*method.size}
				value, expr := bound(typ, m)
				valueID, exprID := t.methodValues(typ, m)
				x.text("name", m.Name())
				x.pointer("typ", place(value))
				x.pointer("full", place(expr))
				x.number("value", uint64(valueID))
				x.number("expr", uint64(exprID))
			}
		}
		r.number("flags", flags)
	}
	if len(t.typeList) != count {
		panic("a type was numbered after the table of types was laid out")
	}
}

// implementedBy lists the types that implement each interface that has methods, by its number.
func (t *Translator) implementedBy() map[int][]int {
	lists := map[int][]int{}
	for n, typ := range t.typeList {
		i, ok := typ.Underlying().(*types.Interface)
		if !ok || i.NumMethods() == 0 {
			continue
		}
		for m, other := range t.typeList {
			if types.Implements(other, i) {
				lists[n+1] = append(lists[n+1], m+1)
			}
		}
	}
	return lists
}

// kindOf gives the number of reflect.Kind.
func kindOf(typ types.Type) int {
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.UnsafePointer:
			return 26
		case types.String:
			return 24
		case types.Complex64:
			return 15
		case types.Complex128:
			return 16
		}
		return int(u.Kind()-types.Bool) + 1 // the same order, from bool to float64
	case *types.Array:
		return 17
	case *types.Chan:
		return 18
	case *types.Signature:
		return 19
	case *types.Interface:
		return 20
	case *types.Map:
		return 21
	case *types.Pointer:
		return 22
	case *types.Slice:
		return 23
	case *types.Struct:
		return 25
	}
	panic(fmt.Sprintf("kindOf: %s", typ))
}

// nameAndPath gives the name and package path of a type with a name.
func nameAndPath(typ types.Type) (name, path string) {
	switch t := types.Unalias(typ).(type) {
	case *types.Basic:
		return basicName(t), ""
	case *types.Named:
		name = t.Obj().Name()
		if n := t.TypeArgs().Len(); n > 0 {
			args := make([]string, n)
			for i := range args {
				args[i] = writeType(t.TypeArgs().At(i), packagePath)
			}
			name += "[" + strings.Join(args, ",") + "]"
		}
		if pkg := t.Obj().Pkg(); pkg != nil {
			path = packagePath(pkg)
		}
	}
	return name, path
}

func packagePath(p *types.Package) string {
	if p.Name() == "main" {
		return "main"
	}
	return p.Path()
}

func basicName(t *types.Basic) string {
	switch t.Kind() { // byte and rune are other names for these
	case types.Uint8:
		return "uint8"
	case types.Int32:
		return "int32"
	case types.UnsafePointer:
		return "unsafe.Pointer"
	}
	return t.Name()
}

// typeString writes a type as Go's reflect does.
func typeString(typ types.Type) string { return writeType(typ, (*types.Package).Name) }

func writeType(typ types.Type, qualifier func(*types.Package) string) string {
	write := func(t types.Type) string { return writeType(t, qualifier) }
	switch t := types.Unalias(typ).(type) {
	case *types.Basic:
		return basicName(t)
	case *types.Named:
		name, _ := nameAndPath(t)
		if t.Obj().Pkg() == nil {
			return name
		}
		return qualifier(t.Obj().Pkg()) + "." + name
	case *types.Pointer:
		return "*" + write(t.Elem())
	case *types.Slice:
		return "[]" + write(t.Elem())
	case *types.Array:
		return "[" + strconv.FormatInt(t.Len(), 10) + "]" + write(t.Elem())
	case *types.Map:
		return "map[" + write(t.Key()) + "]" + write(t.Elem())
	case *types.Chan:
		elem := write(t.Elem())
		if c, ok := types.Unalias(t.Elem()).(*types.Chan); ok && t.Dir() != types.SendOnly && c.Dir() == types.RecvOnly {
			elem = "(" + elem + ")"
		}
		return [...]string{types.SendRecv: "chan ", types.SendOnly: "chan<- ", types.RecvOnly: "<-chan "}[t.Dir()] + elem
	case *types.Signature:
		return "func" + writeSignature(t, write)
	case *types.Struct:
		var fields []string
		for i := range t.NumFields() {
			f := t.Field(i)
			text := write(f.Type())
			if !f.Embedded() {
				text = f.Name() + " " + text
			}
			if t.Tag(i) != "" {
				text += " " + strconv.Quote(t.Tag(i))
			}
			fields = append(fields, text)
		}
		if len(fields) == 0 {
			return "struct {}"
		}
		return "struct { " + strings.Join(fields, "; ") + " }"
	case *types.Interface:
		var methods []string
		for m := range t.Methods() {
			name := m.Name()
			if !m.Exported() {
				name = qualifier(m.Pkg()) + "." + name
			}
			methods = append(methods, name+writeSignature(m.Signature(), write))
		}
		if len(methods) == 0 {
			return "interface {}"
		}
		return "interface { " + strings.Join(methods, "; ") + " }"
	}
	return types.TypeString(typ, qualifier)
}

func writeSignature(t *types.Signature, write func(types.Type) string) string {
	list := func(vars *types.Tuple, variadic bool) string {
		out := make([]string, vars.Len())
		for i := range out {
			if variadic && i == len(out)-1 {
				out[i] = "..." + write(vars.At(i).Type().Underlying().(*types.Slice).Elem())
			} else {
				out[i] = write(vars.At(i).Type())
			}
		}
		return strings.Join(out, ", ")
	}
	text := "(" + list(t.Params(), t.Variadic()) + ")"
	switch t.Results().Len() {
	case 0:
		return text
	case 1:
		return text + " " + list(t.Results(), false)
	}
	return text + " (" + list(t.Results(), false) + ")"
}

// emitMaps writes the operations on maps that reflect calls with the number of the map type.
func (t *Translator) emitMaps() {
	type kind struct {
		text, key, elem string
		ids             []string
	}
	byText := map[string]*kind{}
	var order []*kind
	for n, typ := range t.typeList {
		m, ok := typ.Underlying().(*types.Map)
		if !ok {
			continue
		}
		text := t.typ(m)
		k := byText[text]
		if k == nil {
			k = &kind{text: text, key: t.typ(m.Key()), elem: t.typ(m.Elem())}
			byText[text] = k
			order = append(order, k)
		}
		k.ids = append(k.ids, fmt.Sprint(n+1))
	}
	write := func(goName, head, zero, body string) {
		if t.reach.Natives["reflect."+goName] == 0 {
			return
		}
		f := t.file("gen", "reflect")
		fmt.Fprintf(&f.body, "\n@overflow(wrap)\npub fn %s needs { rt.Go } {\n    match t {\n", head)
		for _, k := range order {
			text := strings.NewReplacer("MAP", k.text, "KEY", k.key, "ELEM", k.elem).Replace(body)
			fmt.Fprintf(&f.body, "        %s => { %s }\n", strings.Join(k.ids, " | "), text)
		}
		fmt.Fprintf(&f.body, "        _ => { %s }\n    }\n}\n", zero)
	}
	write("mapMake", "map_make(t: u32, hint: i64) -> u32", "0", "rt.Map.make<KEY, ELEM>(hint).h")
	write("mapFind", "map_find(t: u32, m: u32, key: u64) -> u64", "0", "let x = MAP { h: m }; let (v, ok) = x.get2(rt.load<KEY>(key)); if ok { rt.Ptr.new<ELEM>(v).addr() } else { 0 }")
	write("mapPlace", "map_place(t: u32, m: u32, key: u64) -> u64", "0", "let x = MAP { h: m }; x.place(rt.load<KEY>(key))")
	write("mapDelete", "map_delete(t: u32, m: u32, key: u64)", "", "let x = MAP { h: m }; x.delete(rt.load<KEY>(key))")
	write("mapKey", "map_key(t: u32, m: u32, entry: i64) -> u64", "0", "let x = MAP { h: m }; rt.Ptr.new<KEY>(x.key_at(entry)).addr()")
	write("mapValue", "map_value(t: u32, m: u32, entry: i64) -> u64", "0", "let x = MAP { h: m }; rt.Ptr.new<ELEM>(x.value_at(entry)).addr()")
	write("mapClear", "map_clear(t: u32, m: u32)", "", "let x = MAP { h: m }; x.clear()")
}

// emitCalls writes the function that calls a function value with arguments in memory. Each different call
// is a function of its own: Blood can't build one function with a thousand of them.
func (t *Translator) emitCalls() {
	if t.reach.Natives["reflect.callFunc"] == 0 {
		return
	}
	f := t.file("gen", "reflect")
	const params = "f: u64, args: rt.Slice<u64>, results: rt.Slice<u64>) needs { rt.Go }"
	var calls []string
	users := map[string][]string{} // The types for each call.
	for n, typ := range t.typeList {
		sig, ok := typ.Underlying().(*types.Signature)
		if !ok {
			continue
		}
		args := []string{"rt.load<rt.Func>(f)"}
		for i := range sig.Params().Len() {
			args = append(args, fmt.Sprintf("rt.load<%s>(args.at(%d))", t.typ(sig.Params().At(i).Type()), i))
		}
		call := "gen." + t.sigOf(sig).name + "(" + strings.Join(args, ", ") + ")"
		names := make([]string, sig.Results().Len())
		for i := range names {
			names[i] = fmt.Sprintf("r%d", i)
		}
		switch len(names) {
		case 0:
		case 1:
			call = "let r0 = " + call
		default:
			call = "let (" + strings.Join(names, ", ") + ") = " + call
		}
		for i, name := range names {
			call += fmt.Sprintf("; rt.store<%s>(results.at(%d), %s)", t.typ(sig.Results().At(i).Type()), i, name)
		}
		if users[call] == nil {
			calls = append(calls, call)
		}
		users[call] = append(users[call], strconv.Itoa(n+1))
	}
	branches := ""
	for i, call := range calls {
		fmt.Fprintf(&f.body, "\nfn call_func%d(%s { %s }\n", i, params, call)
		branches += fmt.Sprintf("        %s => call_func%d(f, args, results)\n", strings.Join(users[call], " | "), i)
	}
	fmt.Fprintf(&f.body, "\npub fn call_func(t: u32, %s {\n    match t {\n%s        _ => {}\n    }\n}\n", params, branches)
}

// reflected notes that the table of types is reached: from now on a type counts as used in an
// interface when a used type mentions it.
func (r *Reach) reflected(table *types.Var) {
	r.typeTable = table
	for _, t := range slices.Clone(r.seenOrder) {
		for _, p := range parts(t) {
			r.typ(p)
		}
	}
}
