package main

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Constant data: string literals, and package variables whose first value is known now. They are
// part of the program file and copied to the heap at startup, so their addresses are constants.
//
//	rt.DATA:  text   all string literals that are valid UTF-8
//	          data   everything else, in words
//	          bss    package variables that start as zero
const dataStart = 0x40000 // rt.DATA

type reloc struct {
	at     int64 // in data
	kind   relocKind
	target int64  // relData: offset in data; relVar: unused
	text   string // relText
	v      *types.Var
}

type relocKind int

const (
	relText   relocKind = iota // a string: 8 bytes
	relAddr                    // an address in data: 8 bytes
	relHandle                  // a handle of something in data: 4 bytes
	relVar                     // a handle of a package variable: 4 bytes
)

type static struct {
	t      *Translator
	data   []byte
	relocs []reloc
	text   strings.Builder
	textAt map[string]int64 // offset in text
	rawAt  map[string]int64 // offset in data, for strings that are not UTF-8
	vars   map[*types.Var]int64
	// Variables that are pointers to static data and never change: a constant holds the pointer itself.
	constant map[*types.Var]bool
	points   map[*types.Var]int64
	bss      int64
	bssAt    map[*types.Var]int64
	tables   map[*types.Var]table
}

// table has the entries of a map that a package variable starts with: see map_of in rt/map.blood.
type table struct {
	at    int64 // in data
	name  string
	count int
	size  int64 // of an entry
}

func newStatic(t *Translator) *static {
	return &static{t: t, textAt: map[string]int64{}, rawAt: map[string]int64{}, vars: map[*types.Var]int64{}, constant: map[*types.Var]bool{}, points: map[*types.Var]int64{}, bssAt: map[*types.Var]int64{}, tables: map[*types.Var]table{}}
}

func (s *static) alloc(size int64) int64 {
	at := roundUp(int64(len(s.data)), 8)
	s.data = append(s.data, make([]byte, at+roundUp(size, 8)-int64(len(s.data)))...)
	return at
}

// variable tries to store the first value of a package variable in the data.
func (s *static) variable(v *types.Var, init ast.Expr, pkg *Package) {
	size, _ := s.t.sizeof(v.Type())
	data, relocs := len(s.data), len(s.relocs)
	at := s.alloc(size)
	if !s.encode(at, v.Type(), init, pkg) {
		s.undo(data, relocs)
		s.table(v, init, pkg)
		return
	}
	s.vars[v] = at
	if isPointer(v.Type()) && !s.t.mutated[v] {
		for _, r := range s.relocs[relocs:] {
			if r.at == at && r.kind == relHandle {
				s.constant[v], s.points[v] = true, r.target
			}
		}
	}
}

func (s *static) undo(data, relocs int) {
	s.data, s.relocs = s.data[:data], s.relocs[:relocs]
	maps.DeleteFunc(s.rawAt, func(_ string, at int64) bool { return at >= int64(data) })
}

// table tries to store the entries of the map that a package variable starts with. The map itself is made at the start.
func (s *static) table(v *types.Var, init ast.Expr, pkg *Package) {
	m, ok := v.Type().Underlying().(*types.Map)
	if !ok {
		return
	}
	lit, ok := ast.Unparen(init).(*ast.CompositeLit)
	if !ok || len(lit.Elts) == 0 {
		return
	}
	keySize, _ := s.t.sizeof(m.Key())
	elemSize, _ := s.t.sizeof(m.Elem())
	elemAlign := s.t.naturalAlign(m.Elem())
	value := roundUp(keySize, elemAlign)
	size := roundUp(value+elemSize, max(s.t.naturalAlign(m.Key()), elemAlign))
	data, relocs := len(s.data), len(s.relocs)
	at := s.alloc(size * int64(len(lit.Elts)))
	for i, x := range lit.Elts {
		x := x.(*ast.KeyValueExpr)
		to := at + int64(i)*size
		// Only for constants Go has checked that they are different.
		if pkg.Info.Types[x.Key].Value == nil || !s.encode(to, m.Key(), x.Key, pkg) || !s.element(to+value, m.Elem(), x.Value, pkg) {
			s.undo(data, relocs)
			return
		}
	}
	s.tables[v] = table{at: at, name: fmt.Sprintf("MAP%d", len(s.tables)+1), count: len(lit.Elts), size: size}
}

func (s *static) zero(v *types.Var) {
	size, _ := s.t.sizeof(v.Type())
	s.bssAt[v] = s.bss
	s.bss += roundUp(max(size, 8), 8)
}

func (s *static) put(at, size int64, v uint64) {
	for i := range size {
		s.data[at+i] = byte(v >> (8 * i))
	}
}

func (s *static) encode(at int64, typ types.Type, e ast.Expr, pkg *Package) bool {
	e = ast.Unparen(e)
	tv := pkg.Info.Types[e]
	if tv.IsNil() {
		return true
	}
	if types.IsInterface(typ) {
		from := tv.Type
		if types.IsInterface(from) {
			return false
		}
		from = types.Default(from)
		s.put(at, 4, uint64(s.t.typeID(from)))
		if tv.Value != nil {
			if b := from.Underlying().(*types.Basic); b.Info()&types.IsString != 0 {
				s.put(at+4, 4, 1)
			} else if b.Info()&types.IsFloat != 0 {
				s.put(at+4, 4, 2)
				from = types.Typ[types.Float64]
			}
			return s.constantValue(at+8, from, tv.Value, true)
		}
		return s.t.boxing(from) == boxHandle && !isMap(from) && s.encode(at+8, from, e, pkg)
	}
	if tv.Value != nil {
		return s.constantValue(at, typ, tv.Value, false)
	}
	switch e := e.(type) {
	case *ast.CompositeLit:
		return s.composite(at, typ, e, pkg)
	case *ast.UnaryExpr:
		if lit, ok := ast.Unparen(e.X).(*ast.CompositeLit); ok && e.Op == token.AND {
			return s.pointer(at, typ.Underlying().(*types.Pointer).Elem(), lit, pkg)
		}
		if id, ok := ast.Unparen(e.X).(*ast.Ident); ok && e.Op == token.AND {
			if v, ok := pkg.Info.Uses[id].(*types.Var); ok && v.Parent() == pkg.Types.Scope() {
				s.relocs = append(s.relocs, reloc{at: at, kind: relVar, v: v})
				return true
			}
		}
	case *ast.Ident, *ast.SelectorExpr:
		if _, ok := typ.Underlying().(*types.Signature); !ok {
			return false
		}
		id, ok := e.(*ast.Ident)
		if !ok {
			id = e.(*ast.SelectorExpr).Sel
			if pkg.Info.Selections[e.(*ast.SelectorExpr)] != nil {
				return false
			}
		}
		if _, ok := pkg.Info.Uses[id].(*types.Func); !ok || s.t.reach.recovers(pkg.Info, e) {
			return false
		}
		at0 := &fn{t: s.t, pkg: pkg, ns: "gen", vars: &varUse{}}
		at0.top = at0
		name, _ := at0.staticFunc(e)
		sig := typ.Underlying().(*types.Signature)
		s.put(at, 4, uint64(s.t.sigOf(sig).target(name+"("+strings.Join(paramNames(sig.Params().Len()), ", ")+")")))
		return true
	}
	return false
}

func (s *static) constantValue(at int64, typ types.Type, v constant.Value, wide bool) bool {
	b, ok := typ.Underlying().(*types.Basic)
	if !ok {
		return false
	}
	size, _ := s.t.sizeof(b)
	if wide {
		size = 8
	}
	switch {
	case b.Info()&types.IsBoolean != 0:
		if constant.BoolVal(v) {
			s.put(at, size, 1)
		}
	case b.Info()&types.IsString != 0:
		if text := constant.StringVal(v); text != "" {
			s.relocs = append(s.relocs, reloc{at: at, kind: relText, text: text})
			s.addText(text)
		}
	case b.Info()&types.IsInteger != 0:
		i := constant.ToInt(v)
		if n, exact := constant.Uint64Val(i); exact {
			s.put(at, size, n)
		} else if n, exact := constant.Int64Val(i); exact {
			s.put(at, size, uint64(n))
		} else {
			return false
		}
	case b.Info()&types.IsFloat != 0:
		if size == 4 {
			f, _ := constant.Float32Val(constant.ToFloat(v))
			s.put(at, 4, uint64(math.Float32bits(f)))
		} else {
			f, _ := constant.Float64Val(constant.ToFloat(v))
			s.put(at, 8, math.Float64bits(f))
		}
	default:
		return false
	}
	return true
}

func (s *static) pointer(at int64, elem types.Type, lit *ast.CompositeLit, pkg *Package) bool {
	size, _ := s.t.sizeof(elem)
	block := s.alloc(size)
	s.relocs = append(s.relocs, reloc{at: at, kind: relHandle, target: block})
	return s.composite(block, elem, lit, pkg)
}

// element encodes a value in a composite literal, which can leave out the type of another one.
func (s *static) element(at int64, typ types.Type, x ast.Expr, pkg *Package) bool {
	if lit, ok := ast.Unparen(x).(*ast.CompositeLit); ok && lit.Type == nil {
		if ptr, ok := typ.Underlying().(*types.Pointer); ok {
			return s.pointer(at, ptr.Elem(), lit, pkg)
		}
		return s.composite(at, typ, lit, pkg)
	}
	return s.encode(at, typ, x, pkg)
}

func (s *static) composite(at int64, typ types.Type, e *ast.CompositeLit, pkg *Package) bool {
	list := func(at int64, elem types.Type) bool {
		size, _ := s.t.sizeof(elem)
		i := int64(0)
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				i, _ = constant.Int64Val(constant.ToInt(pkg.Info.Types[kv.Key].Value))
				x = kv.Value
			}
			if !s.element(at+i*size, elem, x, pkg) {
				return false
			}
			i++
		}
		return true
	}
	switch u := typ.Underlying().(type) {
	case *types.Struct:
		st := s.t.layout(s.t.structOf(typ))
		for i, x := range e.Elts {
			path := []int{i}
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				path, x = fieldPath(u, pkg.Types, kv.Key.(*ast.Ident).Name), kv.Value
			}
			in, to := st, at
			for _, i := range path[:len(path)-1] {
				to += in.fields[i].off
				in = s.t.layout(s.t.structOf(in.fields[i].typ))
			}
			f := in.fields[path[len(path)-1]]
			if !s.element(to+f.off, f.typ, x, pkg) {
				return false
			}
		}
		return true
	case *types.Array:
		return list(at, u.Elem())
	case *types.Slice:
		n, i := int64(0), int64(0)
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				i, _ = constant.Int64Val(constant.ToInt(pkg.Info.Types[kv.Key].Value))
			}
			i++
			n = max(n, i)
		}
		size, _ := s.t.sizeof(u.Elem())
		block := s.alloc(max(n*size, 8))
		s.relocs = append(s.relocs, reloc{at: at, kind: relAddr, target: block})
		s.put(at+8, 4, uint64(n))
		s.put(at+12, 4, uint64(n))
		return list(block, u.Elem())
	}
	return false
}

func (s *static) addText(text string) {
	if !utf8.ValidString(text) {
		if _, ok := s.rawAt[text]; !ok {
			at := s.alloc(int64(len(text)))
			copy(s.data[at:], text)
			s.rawAt[text] = at
		}
		return
	}
	if _, ok := s.textAt[text]; !ok {
		s.textAt[text] = int64(s.text.Len())
		s.text.WriteString(text)
	}
}

func (s *static) dataAt() int64 { return dataStart + roundUp(int64(s.text.Len()), 8) }

func (s *static) strBits(text string) uint64 {
	at, ok := s.textAt[text]
	if ok {
		at += dataStart
	} else {
		at = s.dataAt() + s.rawAt[text]
	}
	return uint64(at)<<28 | uint64(len(text))
}

func (s *static) varHandle(v *types.Var) int64 {
	if at, ok := s.points[v]; ok {
		return (s.dataAt() + at) / 8
	}
	if at, ok := s.vars[v]; ok {
		return (s.dataAt() + at) / 8
	}
	at, ok := s.bssAt[v]
	if !ok {
		panic("no place for the variable " + v.Name())
	}
	return (s.dataAt() + roundUp(int64(len(s.data)), 8) + at) / 8
}

// finish fills in the addresses and writes the constants.
func (s *static) finish(f *File, boxes int64) {
	for _, r := range s.relocs {
		switch r.kind {
		case relText:
			s.put(r.at, 8, s.strBits(r.text))
		case relAddr:
			s.put(r.at, 8, uint64(s.dataAt()+r.target))
		case relHandle:
			s.put(r.at, 4, uint64(s.dataAt()+r.target)/8)
		case relVar:
			s.put(r.at, 4, uint64(s.varHandle(r.v)))
		}
	}
	s.writeText()
	s.writeData()
	for _, m := range slices.SortedFunc(maps.Values(s.tables), func(a, b table) int { return cmp.Compare(a.at, b.at) }) {
		fmt.Fprintf(&f.body, "\n/// The entries of a map.\npub const %s: u64 = %d\n", m.name, s.dataAt()+m.at)
	}
	fmt.Fprintf(&f.body, "\n/// The table of what boxed values consist of: see box_part in rt/value.blood.\npub const BOXES: u64 = %d\n", s.dataAt()+boxes)
	fmt.Fprintf(&f.body, "\n/// The bytes behind TEXT and DATA: their other parts, and the variables that start as zero.\npub const BSS: u64 = %d\n", s.bss)
}

// How much one constant gets, in bytes of text and in words of data. Blood refuses a file of more than
// 16 MiB. Before 0.0.24 it also failed for a text of more than 8 MiB and for 400,000 words.
const (
	maxText = 4 << 20
	maxData = 250_000
)

// writeData writes the first values of the package variables, and load_words, which copies them to the heap.
func (s *static) writeData() {
	words := roundUp(int64(len(s.data)), 8) / 8
	copies := ""
	for i, at := 1, int64(0); i == 1 || at < words; i++ {
		n := min(maxData, words-at)
		name := "DATA"
		if i > 1 {
			name = fmt.Sprintf("DATA%d", i)
			s.bss += n * 8 // For rt.boot, which only knows the length of the first part.
		}
		copies += fmt.Sprintf("    store_words(%d, %s)\n", s.dataAt()+at*8, name)
		f := s.t.file("gen", strings.ToLower(name))
		fmt.Fprintf(&f.body, "\n/// The first values of package variables.\npub const %s: [u64; %d] = [", name, max(n, 1))
		for w := at; w < at+n; w++ {
			if w%8 == 0 {
				f.body.WriteString("\n   ")
			}
			fmt.Fprintf(&f.body, " %d,", binary.LittleEndian.Uint64(s.data[w*8:]))
		}
		if n == 0 {
			f.body.WriteString("0")
		}
		f.body.WriteString("\n]\n")
		at += n
	}
	f := s.t.file("gen", "data")
	fmt.Fprintf(&f.body, "\npub fn load_words() needs { rt.Go } {\n%s}\n", copies)
}

// writeText writes the string literals. The runtime copies TEXT to the heap, and load_text what is left.
func (s *static) writeText() {
	text := s.text.String()
	at := int64(dataStart)
	copies := ""
	for i := 1; i == 1 || text != ""; i++ {
		n := min(maxText, len(text))
		for n < len(text) && !utf8.RuneStart(text[n]) {
			n--
		}
		name := "TEXT"
		if i > 1 {
			name = fmt.Sprintf("TEXT%d", i)
			copies += fmt.Sprintf("    rt.copy_in(%d, %s)\n", at, name)
			s.bss += roundUp(int64(n), 8) // For rt.boot, which only knows the length of the first part.
		}
		f := s.t.file("gen", strings.ToLower(name))
		fmt.Fprintf(&f.body, "\n/// String literals.\npub const %s: str = %s\n", name, quote(text[:n]))
		text = text[n:]
		at += int64(n)
	}
	f := s.t.file("gen", "text")
	fmt.Fprintf(&f.body, "\npub fn load_text() needs { rt.Go } {\n%s}\n", copies)
}

// quote writes a Blood string literal.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '$':
			b.WriteString("$$")
		case r == '\n':
			b.WriteString("\\n")
		case r == '\r':
			b.WriteString("\\r")
		case r == '\t':
			b.WriteString("\\t")
		case r < 0x20 || r >= 0x7f && r < 0xa0 || r >= 0x2000 && r < 0x2070 || r == 0xfeff || r == 0xad:
			fmt.Fprintf(&b, "\\u{%x}", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
