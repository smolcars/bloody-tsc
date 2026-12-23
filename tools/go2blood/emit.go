package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// staticVars finds the package variables whose first value is constant data.
func (t *Translator) staticVars() {
	for _, p := range t.prog.Order {
		if p.Info == nil {
			continue
		}
		t.embeds(p)
		for _, init := range p.Info.InitOrder {
			if _, ok := t.reach.Vars[init.Lhs[0]]; ok && len(init.Lhs) == 1 {
				t.guard(init.Lhs[0].Name(), func() { t.static.variable(init.Lhs[0], init.Rhs, p) })
			}
		}
	}
}

// embeds stores the files that //go:embed names.
func (t *Translator) embeds(p *Package) {
	for _, f := range p.Files {
		for _, d := range f.Decls {
			gen, ok := d.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				spec := spec.(*ast.ValueSpec)
				doc := spec.Doc
				if !gen.Lparen.IsValid() {
					doc = gen.Doc
				}
				v, _ := p.Info.Defs[spec.Names[0]].(*types.Var)
				if _, reached := t.reach.Vars[v]; doc == nil || !reached {
					continue
				}
				for _, line := range doc.List {
					name, ok := strings.CutPrefix(line.Text, "//go:embed ")
					if !ok {
						continue
					}
					data, err := os.ReadFile(filepath.Join(filepath.Dir(t.prog.Fset.Position(f.Pos()).Filename), strings.TrimSpace(name)))
					if b, ok := v.Type().Underlying().(*types.Basic); err != nil || !ok || b.Kind() != types.String {
						t.problem(v.Pos(), "embedding %s in a %s: %v", name, v.Type(), err)
						continue
					}
					if t.mutated[v] {
						t.problem(v.Pos(), "assigning or pointing to a variable with a file")
						continue
					}
					t.addFile(v, string(data))
				}
			}
		}
	}
}

// packageVars gives every reached package variable its place and first value.
func (t *Translator) packageVars() {
	for _, p := range t.prog.Order {
		if p.Info == nil {
			continue
		}
		var c *fn
		count, part := 0, 0
		ns := namespace(p.Path)
		start := func() *fn {
			part++
			count = 0
			c := &fn{t: t, pkg: p, ns: ns, name: fmt.Sprintf("init%d_", part), locals: map[*types.Var]*local{}, depth: 1, sig: types.NewSignatureType(nil, nil, nil, nil, nil, false)}
			c.top = c
			return c
		}
		finish := func() {
			if c == nil || c.body.Len() == 0 {
				return
			}
			f := t.file(ns, "init_")
			fmt.Fprintf(&f.body, "\n@overflow(wrap)\npub fn %s() needs { rt.Go } {\n%s}\n", c.name, c.withEnds())
			for _, l := range c.lifted {
				f.body.WriteString(l)
			}
			t.inits = append(t.inits, ns+"."+c.name+"()")
			c = nil
		}
		done := map[*types.Var]bool{}
		for _, init := range p.Info.InitOrder {
			reached := false
			for _, v := range init.Lhs {
				if _, ok := t.reach.Vars[v]; ok {
					reached = true
				}
				done[v] = true
			}
			if !reached {
				continue
			}
			if _, ok := t.static.vars[init.Lhs[0]]; ok {
				continue
			}
			for _, v := range init.Lhs {
				if v.Name() != "_" {
					t.static.zero(v)
				}
			}
			// Blood's compiler overflows its stack for a function with hundreds of nested allocations.
			if c == nil || count >= 100 || c.body.Len() > 8<<10 {
				finish()
				c = start()
			}
			count++
			if m, ok := t.static.tables[init.Lhs[0]]; ok {
				v := init.Lhs[0]
				typ := v.Type().Underlying().(*types.Map)
				t.needKey(typ.Key())
				c.emit("%s", c.store(c.varPlace(v), fmt.Sprintf("%s { h: rt.map_of<%s>(gen.%s, %d, %d) }", t.typ(typ), t.typ(typ.Key()), m.name, m.count, m.size)))
				continue
			}
			c.vars = c.analyze(init.Rhs)
			c.hoisted = nil
			c.sequence(init.Rhs)
			if len(init.Lhs) == 1 {
				v := init.Lhs[0]
				if v.Name() == "_" {
					c.emit("let _ = %s", c.to(init.Rhs, v.Type(), true))
					continue
				}
				c.emit("%s", c.store(c.varPlace(v), c.to(init.Rhs, v.Type(), true)))
				continue
			}
			text, from := c.pair(init.Rhs)
			names := make([]string, len(init.Lhs))
			for i := range names {
				names[i] = c.tempName()
			}
			c.emit("let (%s) = %s", strings.Join(names, ", "), text)
			for i, v := range init.Lhs {
				if v.Name() != "_" {
					c.emit("%s", c.store(c.varPlace(v), c.converted(names[i], from[i], v.Type())))
				}
			}
		}
		finish()
		for _, v := range t.reach.VarOrder {
			if v.Pkg() == p.Types && !done[v] && t.embedded[v] == nil {
				t.static.zero(v)
			}
		}
		if t.reach.inits[p] {
			t.initFuncs(p, ns)
		}
	}
}

func (t *Translator) initFuncs(p *Package, ns string) {
	n := 0
	for _, f := range p.Files {
		for _, d := range f.Decls {
			d, ok := d.(*ast.FuncDecl)
			if !ok || d.Recv != nil || d.Name.Name != "init" {
				continue
			}
			n++
			c := &fn{t: t, pkg: p, ns: ns, name: fmt.Sprintf("initfn%d_", n), locals: map[*types.Var]*local{}, depth: 1, sig: types.NewSignatureType(nil, nil, nil, nil, nil, false)}
			c.top = c
			c.vars = c.analyze(d)
			c.comments = commentsIn(p, d)
			c.funcBody(d.Body, d.Type)
			out := t.file(ns, "init_")
			out.body.WriteString("\n")
			name, results := c.splitResults(&out.body, c.name, nil, nil, c.sig)
			fmt.Fprintf(&out.body, "@overflow(wrap)\npub fn %s(%s) needs { rt.Go } {\n%s}\n", name, results, c.withEnds())
			for _, l := range c.lifted {
				out.body.WriteString(l)
			}
			t.inits = append(t.inits, ns+"."+c.name+"()")
		}
	}
}

// emitSigs writes the functions that call function values.
func (t *Translator) emitSigs() {
	f := t.file("gen", "call")
	for _, s := range t.sigOrder {
		params := []string{"f: rt.Func"}
		for i := range s.sig.Params().Len() {
			params = append(params, fmt.Sprintf("a%d: %s", i, t.typ(s.sig.Params().At(i).Type())))
		}
		result := ""
		if s.sig.Results().Len() > 0 {
			result = " -> " + t.typ(s.sig.Results())
		}
		var ids []string
		for i := range s.targets {
			ids = append(ids, fmt.Sprint(i+1))
		}
		t.emitMatch(f, s.name, "f.id()", params, result, ids, s.targets, s.sig)
	}
}

// emitMatch writes a function that makes one of many calls. Each call is in a function of its own, with the same
// parameters, so the jump to it is all that this one does. Otherwise LLVM puts the small ones in here, and each call
// saves the registers that the largest of them needs. For a few calls that doesn't matter.
func (t *Translator) emitMatch(f *File, name, on string, params []string, result string, ids, calls []string, sig *types.Signature) {
	if len(calls) > 3 {
		var args []string
		for _, p := range params {
			arg, _, _ := strings.Cut(p, ":")
			args = append(args, arg)
		}
		calls = slices.Clone(calls)
		for i, call := range calls {
			own := fmt.Sprintf("%s_case%d", name, i+1)
			fmt.Fprintf(&f.body, "\n@inline(never)\n@overflow(wrap)\npriv fn %s(%s)%s needs { rt.Go } { %s }\n", own, strings.Join(params, ", "), result, call)
			calls[i] = own + "(" + strings.Join(args, ", ") + ")"
		}
	}
	fmt.Fprintf(&f.body, "\n@overflow(wrap)\npub fn %s(%s)%s needs { rt.Go } {\n    match %s {\n", name, strings.Join(params, ", "), result, on)
	for i, call := range calls {
		fmt.Fprintf(&f.body, "        %s => { %s }\n", ids[i], call)
	}
	if result == "" {
		f.body.WriteString("        _ => { nil_call() }\n    }\n}\n")
	} else {
		fmt.Fprintf(&f.body, "        _ => { nil_call(); %s }\n    }\n}\n", t.zero(sig.Results()))
	}
}

// implementers lists the types in interfaces that have the methods of i.
func (t *Translator) implementers(i *types.Interface) []int {
	var ids []int
	for n, typ := range t.typeList {
		if types.Implements(typ, i) && !types.IsInterface(typ) {
			ids = append(ids, n+1)
		}
	}
	return ids
}

func (t *Translator) implementsTest(i *types.Interface) string {
	key := t.prog.typeKey(i)
	if name, ok := t.tests[key]; ok {
		return name
	}
	parts := []string{"is"}
	for m := range i.Methods() {
		if len(parts) == 4 {
			break
		}
		parts = append(parts, m.Name())
	}
	name := t.names.get("gen", clip(strings.Join(parts, "_")), "test "+key)
	t.tests[key] = name
	t.testOrder = append(t.testOrder, i)
	return name
}

// emitDispatch writes the functions that call interface methods, and the tests for interfaces.
func (t *Translator) emitDispatch() {
	f := t.file("gen", "method")
	at := &fn{t: t, ns: "gen", vars: &varUse{}}
	at.top = at
	// Writing one can need others: an embedded interface calls on.
	for n := 0; n < len(t.methodOrder); n++ {
		d := t.methodOrder[n]
		params := []string{"i: rt.Iface"}
		for k := range d.sig.Params().Len() {
			params = append(params, fmt.Sprintf("a%d: %s", k, t.typ(d.sig.Params().At(k).Type())))
		}
		result := ""
		if d.sig.Results().Len() > 0 {
			result = " -> " + t.typ(d.sig.Results())
		}
		names := paramNames(d.sig.Params().Len())
		byCall := map[string][]string{}
		var order []string
		for _, id := range t.implementers(d.iface) {
			typ := t.typeList[id-1]
			if !t.calls(typ, d.fn) {
				continue
			}
			call := at.callMethod(place{kind: isValue, text: t.fromIface(typ, "i"), typ: typ}, d.fn.Pkg(), d.fn.Name(), nil, func() []string { return names }, d.fn.Pos())
			if byCall[call] == nil {
				order = append(order, call)
			}
			byCall[call] = append(byCall[call], fmt.Sprint(id))
		}
		var ids []string
		for _, call := range order {
			ids = append(ids, strings.Join(byCall[call], " | "))
		}
		t.emitMatch(f, d.name, "i.t", params, result, ids, order, d.sig)
	}
	for _, i := range t.testOrder {
		var ids []string
		for _, id := range t.implementers(i) {
			ids = append(ids, fmt.Sprint(id))
		}
		name := t.tests[t.prog.typeKey(i)]
		fmt.Fprintf(&f.body, "\npub fn %s(t: u32) -> bool {\n    match t {\n", name)
		if len(ids) > 0 {
			fmt.Fprintf(&f.body, "        %s => true\n", strings.Join(ids, " | "))
		}
		f.body.WriteString("        _ => false\n    }\n}\n")
	}
}

// calls says if the method that a type has for an interface method was reached.
func (t *Translator) calls(typ types.Type, method *types.Func) bool {
	fn, args, iface := t.reach.methodInstance(typ, method.Pkg(), method.Name())
	if iface != nil {
		return true
	}
	return t.native(fn) != "" || t.reach.Funcs[t.reach.instanceKey(fn, args)] != nil
}

// emitTypes writes the structs, their handles and the comparison of interfaces.
func (t *Translator) emitTypes() {
	for n := 0; n < len(t.structOrder); n++ { // writing one can find others
		t.emitStruct(t.layout(t.structOrder[n]))
	}
	for _, s := range t.structOrder {
		t.emitKey(s)
	}
	f := t.file("gen", "types")
	f.body.WriteString("\n/// The Go name of a type.\npub fn type_name(t: u32) -> rt.Str {\n    match t {\n")
	for i, typ := range t.typeList {
		fmt.Fprintf(&f.body, "        %d => %s\n", i+1, t.literal(typeString(typ)))
	}
	fmt.Fprintf(&f.body, "        _ => %s\n    }\n}\n", t.literal("<nil>"))
}

func (t *Translator) emitStruct(s *Struct) {
	f := t.file(s.ns, "types")
	b := &f.body
	if s.named != nil {
		pos := t.prog.Fset.Position(s.named.Obj().Pos())
		fmt.Fprintf(b, "\n// Go: %s:%d", pos.Filename[strings.LastIndexByte(pos.Filename, '/')+1:], pos.Line)
	}
	fmt.Fprintf(b, "\n@repr(C)\n@derive(Copy)\npub struct %s {\n", s.name)
	off := int64(0)
	pads := 0
	pad := func(to int64) {
		if to > off {
			fmt.Fprintf(b, "    pad%d_: [u8; %d] = [0; %d],\n", pads, to-off, to-off)
			pads++
			off = to
		}
	}
	for _, fd := range s.fields {
		if fd.size == 0 {
			fmt.Fprintf(b, "    %s: %s = %s,\n", fd.name, t.typ(fd.typ), t.zeroField(fd.typ))
			continue
		}
		if natural := roundUp(off, t.naturalAlign(fd.typ)); natural < fd.off {
			pad(fd.off)
		}
		fmt.Fprintf(b, "    %s: %s = %s,\n", fd.name, t.typ(fd.typ), t.zeroField(fd.typ))
		off = fd.off + fd.size
	}
	if roundUp(off, t.naturalAlign(s.typOf())) < s.size {
		pad(s.size)
	}
	fmt.Fprintf(b, "}\n")
	h := s.name + "Ptr"
	fmt.Fprintf(b, "/// `*%s`\n@repr(transparent)\n@derive(Copy, Eq)\npub struct %s { h: u32 = 0 }\n", s.name, h)
	fmt.Fprintf(b, "@inline(always)\npub fn %s.is_nil(p: %s) -> bool { p.h == 0 }\n", h, h)
	q := s.qualified()
	fmt.Fprintf(b, "@inline(always)\npub fn %s.get_(p: %s) -> %s needs { rt.Go } { rt.load<%s>(rt.addr(p.h)) }\n", h, h, q, q)
	fmt.Fprintf(b, "@inline(always)\npub fn %s.set_(p: %s, v: %s) needs { rt.Go } { rt.store<%s>(rt.addr(p.h), v) }\n", h, h, q, q)
	fmt.Fprintf(b, "@inline(always)\npub fn %s.new_(v: %s) -> %s needs { rt.Go } {\n    let p = %s { h: rt.alloc(%d) }\n    p.set_(v)\n    p\n}\n", h, q, h, h, s.size)
	for _, path := range s.accOrder {
		a := s.accessors[path]
		typ := t.typ(a.typ)
		if a.get {
			fmt.Fprintf(b, "@inline(always)\n@overflow(wrap)\npub fn %s.%s(p: %s) -> %s needs { rt.Go } { rt.load<%s>(%s) }\n", h, escape(path), h, typ, typ, plus("rt.addr(p.h)", a.off))
		}
		if a.set {
			fmt.Fprintf(b, "@inline(always)\n@overflow(wrap)\npub fn %s.set_%s(p: %s, v: %s) needs { rt.Go } { rt.store<%s>(%s, v) }\n", h, path, h, typ, typ, plus("rt.addr(p.h)", a.off))
		}
	}
	if s.needEq {
		var tests []string
		at := &fn{t: t, ns: s.ns, vars: &varUse{}}
		at.top = at
		for _, fd := range s.fields {
			if fd.v.Name() != "_" {
				tests = append(tests, paren(at.compare("a."+fd.name, "b."+fd.name, fd.typ, false)))
			}
		}
		if len(tests) == 0 {
			tests = []string{"true"}
		}
		fmt.Fprintf(b, "pub fn %s.same(a: %s, b: %s) -> bool needs { rt.Go } { %s }\n", s.name, s.name, s.name, strings.Join(tests, " && "))
	}
}

// emitKey makes a struct, or its handle, the key of a map. It comes after all structs: writing a struct
// can find out that another one is a key.
func (t *Translator) emitKey(s *Struct) {
	b := &t.file(s.ns, "types").body
	if s.needKey {
		var parts []string
		for _, fd := range s.fields {
			if fd.v.Name() == "_" {
				continue
			}
			for i := range t.keyParts(fd.typ) {
				parts = append(parts, fmt.Sprintf("rt.Key.part(k.%s, %d)", fd.name, i))
			}
		}
		if len(parts) == 0 {
			parts = []string{"rt.Part.of_bits(0)"}
		}
		fmt.Fprintf(b, "impl rt.Key for %s {\n    @inline(always) fn parts(_k: Self) -> u64 { %d }\n    @inline(always) fn part(k: Self, i: u64) -> rt.Part {\n        match i {\n", s.name, len(parts))
		for i, p := range parts {
			if i == len(parts)-1 {
				fmt.Fprintf(b, "            _ => %s\n", p)
			} else {
				fmt.Fprintf(b, "            %d => %s\n", i, p)
			}
		}
		b.WriteString("        }\n    }\n}\n")
	}
	if s.needPtrKey {
		fmt.Fprintf(b, "impl rt.Key for %s {\n    @inline(always) fn parts(_k: Self) -> u64 { 1 }\n    @inline(always) fn part(k: Self, _i: u64) -> rt.Part { rt.Part.of_bits(k.h.to_u64()) }\n}\n", s.name+"Ptr")
	}
}

func (s *Struct) typOf() types.Type {
	if s.named != nil {
		return s.named
	}
	return s.typ
}

// keyParts counts the parts of a map key, as the runtime's Key does.
func (t *Translator) keyParts(typ types.Type) int {
	switch u := typ.Underlying().(type) {
	case *types.Struct:
		n := 0
		for f := range u.Fields() {
			if f.Name() != "_" {
				n += t.keyParts(f.Type())
			}
		}
		return max(n, 1)
	case *types.Array:
		return int(u.Len()) * t.keyParts(u.Elem())
	case *types.Interface:
		return 2
	case *types.Basic:
		if isComplex(u) {
			return 2
		}
	}
	return 1
}

// naturalAlign is the alignment that Blood gives a type. The translator may want more.
func (t *Translator) naturalAlign(typ types.Type) int64 {
	switch u := typ.Underlying().(type) {
	case *types.Struct:
		a := int64(1)
		for f := range u.Fields() {
			a = max(a, t.naturalAlign(f.Type()))
		}
		return a
	case *types.Array:
		return t.naturalAlign(u.Elem())
	}
	_, a := t.sizeof(typ)
	return a
}

// zeroField is zero without a suffix, for a field's default.
func (t *Translator) zeroField(typ types.Type) string {
	if a, ok := typ.Underlying().(*types.Array); ok && a.Len() > 0 {
		return fmt.Sprintf("[%s; %d]", t.zeroField(a.Elem()), a.Len())
	}
	if b, ok := typ.Underlying().(*types.Basic); ok {
		switch {
		case b.Info()&types.IsInteger != 0:
			return "0"
		case b.Info()&types.IsFloat != 0:
			return "0.0"
		}
	}
	return t.zero(typ)
}

func (t *Translator) emitConsts() {
	at := &fn{t: t}
	for _, k := range t.constOrder {
		f := t.file(namespace(k.Pkg().Path()), "const")
		name := t.consts[k]
		fmt.Fprintf(&f.body, "pub const %s: %s = %s\n", name[strings.LastIndexByte(name, '.')+1:], t.typ(k.Type()), at.constText(k.Val(), k.Type(), false))
	}
	vars := make([]*types.Var, 0, len(t.globals))
	for v := range t.globals {
		vars = append(vars, v)
	}
	sort.Slice(vars, func(i, j int) bool { return t.globals[vars[i]] < t.globals[vars[j]] })
	t.packing.Wait()
	for _, v := range vars {
		if t.embedded[v] != nil {
			t.writeFile(v)
			continue
		}
		f := t.file(namespace(v.Pkg().Path()), "const")
		name := t.globals[v]
		typ := t.typ(types.NewPointer(v.Type()))
		if t.static.constant[v] {
			typ = t.typ(v.Type())
		}
		fmt.Fprintf(&f.body, "pub const %s: %s = %s { h: %d }\n", name[strings.LastIndexByte(name, '.')+1:], typ, typ, t.static.varHandle(v))
	}
	f := t.file("lit", "strings")
	for _, s := range t.literalOrder {
		name := strings.TrimPrefix(t.literals[s], "lit.")
		show := s
		if len(show) > 60 {
			show = show[:60] + "..."
		}
		fmt.Fprintf(&f.body, "pub const %s: rt.Str = rt.Str { v: %d } // %q\n", name, t.static.strBits(s), show)
	}
}

func (t *Translator) emitStart() {
	f := t.file("gen", "start")
	f.body.WriteString(support)
	f.body.WriteString("\n/// Sets the package variables that need code, in Go's order.\npub fn init_packages() needs { rt.Go } {\n")
	for _, call := range t.inits {
		f.body.WriteString("    " + call + "\n")
	}
	f.body.WriteString("}\n\n/// Runs the main function, if the roots have one.\npub fn start() needs { rt.Go } {\n")
	for _, fn := range t.reach.FuncOrder {
		if fn.Obj.Name() == "main" && fn.Obj.Pkg().Name() == "main" {
			f.body.WriteString("    " + namespace(fn.Pkg.Path) + ".main_()\n")
		}
	}
	f.body.WriteString("}\n")
	t.static.finish(t.file("gen", "data"), t.boxes)
}

// boxTable lists what the values that interfaces point to consist of, and which types can't be compared, for the
// runtime: see box_part in rt/value.blood. It gives the place of the table in the data.
func (t *Translator) boxTable() int64 {
	table := t.static.alloc(int64(len(t.typeList)+1) * 4)
	t.static.put(table, 4, uint64(len(t.typeList)))
	for i, typ := range t.typeList {
		if !types.Comparable(typ) {
			at := t.static.alloc(16)
			t.static.put(at, 4, 0xffff_ffff)
			t.static.relocs = append(t.static.relocs, reloc{at: table + int64(i+1)*4, kind: relHandle, target: at},
				reloc{at: at + 8, kind: relText, text: typeString(typ)})
			continue
		}
		if t.boxing(typ) != boxCopy {
			continue
		}
		parts := t.boxParts(nil, typ, 0)
		at := t.static.alloc(int64(len(parts)+1) * 4)
		t.static.relocs = append(t.static.relocs, reloc{at: table + int64(i+1)*4, kind: relHandle, target: at})
		t.static.put(at, 4, uint64(len(parts)))
		for k, p := range parts {
			t.static.put(at+int64(k+1)*4, 4, uint64(p))
		}
	}
	return table
}

func (t *Translator) boxParts(parts []int64, typ types.Type, at int64) []int64 {
	add := func(at, kind int64) { parts = append(parts, at<<3|kind) }
	switch u := typ.Underlying().(type) {
	case *types.Struct:
		for _, f := range t.layout(t.structOf(typ)).fields {
			if f.v.Name() != "_" {
				parts = t.boxParts(parts, f.typ, at+f.off)
			}
		}
	case *types.Array:
		size, _ := t.sizeof(u.Elem())
		for i := range u.Len() {
			parts = t.boxParts(parts, u.Elem(), at+i*size)
		}
	case *types.Interface:
		add(at, 2)
		add(at, 7)
	case *types.Basic:
		size, _ := t.sizeof(u)
		switch {
		case u.Info()&types.IsString != 0:
			add(at, 4)
		case isComplex(u):
			add(at, 4+size/8)
			add(at+size/2, 4+size/8)
		case u.Info()&types.IsFloat != 0:
			add(at, 4+size/4)
		default:
			add(at, int64(bits.TrailingZeros64(uint64(size))))
		}
	default: // handles
		add(at, 2)
	}
	return parts
}

const support = `
/// The bits of a bool in an interface.
@inline(always)
pub fn bool_bits(b: bool) -> u64 { if b { 1 } else { 0 } }

/// Copies the first values of the package variables to the heap.
pub fn load_data() needs { rt.Go } {
    load_text()
    load_words()
    rt.store<u64>(rt.ST_BOXES, BOXES)
}

@overflow(wrap)
fn store_words(at: u64, words: [u64]) needs { rt.Go } {
    let n = words.len()
    let i: u64 = 0
    while i < n {
        rt.store<u64>(at + i * 8, words[i])
        i += 1
    }
}

@inline(always)
pub fn nil_call() needs { rt.Go } {
    nil_call_panics()
    rt.never()
}
@cold
fn nil_call_panics() needs { rt.Go } { rt.panic(rt.Str.of("runtime error: invalid memory address or nil pointer dereference")) }

/// i.(T) for the type number t.
@inline(always)
pub fn expect(i: rt.Iface, t: u32) -> rt.Iface needs { rt.Go } {
    if i.t != t { bad_type(i.t, t) }
    i
}

@inline(always)
pub fn bad_type(got: u32, want: u32) needs { rt.Go } {
    type_panics(got, want)
    rt.never()
}
@cold
fn type_panics(got: u32, want: u32) needs { rt.Go } {
    rt.panic(rt.Str.of("interface conversion: interface is ").concat(type_name(got)).concat(rt.Str.of(", not ")).concat(type_name(want)))
}

/// The same for a type of interface.
@inline(always)
pub fn bad_iface(got: u32, want: str) needs { rt.Go } {
    iface_panics(got, want)
    rt.never()
}
@cold
fn iface_panics(got: u32, want: str) needs { rt.Go } {
    let text = rt.Str.of("interface conversion: ")
    if got == 0 { rt.panic(text.concat(rt.Str.of("interface is nil, not ")).concat(rt.Str.of(want))) }
    rt.panic(text.concat(type_name(got)).concat(rt.Str.of(" is not ")).concat(rt.Str.of(want)).concat(rt.Str.of(": missing method")))
}

/// The receiver of a method that is called later.
@inline(always)
pub fn not_nil(i: rt.Iface) -> rt.Iface needs { rt.Go } {
    if i.is_nil() { nil_call() }
    i
}
`
