package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Translator turns the reached Go functions into Blood files.
type Translator struct {
	prog  *Program
	reach *Reach
	names *names
	files map[string]*File // by path

	structs     map[string]*Struct
	structOrder []*Struct
	pointedAt   map[*types.Var]bool
	rounded     map[string]bool

	typeIDs  map[string]int
	typeList []types.Type

	sigs map[string]*Sig

	copied     map[*ast.FuncDecl]bool // see known.go
	knownKeys  map[string]bool
	knownOrder []*known

	sigOrder []*Sig

	usesRecover bool // see recover.go

	methods     map[string]*Dispatch
	methodOrder []*Dispatch

	consts     map[*types.Const]string
	constOrder []*types.Const

	literals     map[string]string
	literalOrder []string
	static       *static
	boxes        int64 // where the table of boxTable is in the data

	globals  map[*types.Var]string    // the Blood constant that holds the handle
	embedded map[*types.Var]*embedded // variables with the text of a file
	packing  sync.WaitGroup
	mutated  map[*types.Var]bool // package variables that are assigned or pointed to

	natives   map[*types.Func]string
	tests     map[string]string // tests for interfaces, by the key of the type
	testOrder []*types.Interface
	roots     map[string]bool // first parts of the namespaces

	at        token.Pos // the statement that is translated now
	inits     []string  // calls that set the package variables, in order
	problems  map[string]int
	unaligned int // how many places take an address that may not be a multiple of 8
}

// Sig is one function signature with the functions that are used as values of it.
type Sig struct {
	name    string
	sig     *types.Signature
	targets []string // text of the call in each arm, with e_ and the parameters
	ids     map[string]int
}

// Dispatch is one method of an interface.
type Dispatch struct {
	name  string
	iface *types.Interface
	fn    *types.Func
	sig   *types.Signature
}

// File is one output file.
type File struct {
	ns   string
	body strings.Builder
}

func newTranslator(prog *Program, reach *Reach) *Translator {
	t := &Translator{
		prog: prog, reach: reach, names: newNames(), files: map[string]*File{},
		structs: map[string]*Struct{}, pointedAt: map[*types.Var]bool{}, mutated: map[*types.Var]bool{}, embedded: map[*types.Var]*embedded{}, rounded: map[string]bool{},
		typeIDs: map[string]int{}, sigs: map[string]*Sig{}, copied: map[*ast.FuncDecl]bool{}, knownKeys: map[string]bool{}, methods: map[string]*Dispatch{},
		consts: map[*types.Const]string{}, literals: map[string]string{},
		globals: map[*types.Var]string{}, problems: map[string]int{},
		natives: map[*types.Func]string{}, tests: map[string]string{},
	}
	t.static = newStatic(t)
	return t
}

func (t *Translator) file(ns, name string) *File {
	// Blood takes some names of files and folders for tests, and builds leave them out.
	for _, end := range []string{"_spec", "_test", "_tests"} {
		if strings.HasSuffix(name, end) {
			name += "_"
		}
	}
	folder := strings.ReplaceAll(strings.ReplaceAll(ns, "r#", ""), ".", "/") + "/"
	path := strings.Replace(folder, "/tests/", "/tests_/", 1) + name + ".blood"
	f := t.files[path]
	if f == nil {
		f = &File{ns: ns}
		t.files[path] = f
	}
	return f
}

// problem records something that the translator can't do. The output is then not the same program.
func (t *Translator) problem(pos token.Pos, format string, args ...any) {
	what := fmt.Sprintf(format, args...)
	if t.problems[what] == 0 && pos.IsValid() {
		p := t.prog.Fset.Position(pos)
		what = fmt.Sprintf("%s (%s:%d)", what, filepath.Base(p.Filename), p.Line)
	}
	t.problems[what]++
}

func (t *Translator) run(out string) error {
	for _, f := range t.reach.FuncOrder {
		if f.Decl.Body != nil {
			t.findPointedAt(f, f.Decl.Body)
		}
	}
	for p := range t.reach.inits {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if isInit(d) {
					t.findPointedAt(&Func{Pkg: p}, d.(*ast.FuncDecl).Body)
				}
			}
		}
	}
	for _, v := range t.reach.VarOrder {
		if init := t.reach.Vars[v]; init.Value != nil {
			t.findPointedAt(&Func{Pkg: init.Pkg}, init.Value)
		}
	}
	t.alignForReflection()
	t.staticVars()
	for _, f := range t.reach.FuncOrder {
		t.guard(f.Key, func() { t.function(f, nil) })
	}
	t.packageVars()
	for n := 0; n < len(t.knownOrder); n++ { // writing one can need others
		k := t.knownOrder[n]
		t.guard(k.f.Key+k.suffix, func() { t.function(k.f, k) })
	}
	t.describeTypes()
	t.emitPanicText()
	t.emitDispatch()
	t.sigOf(types.NewSignatureType(nil, nil, nil, nil, nil, false)) // the runtime calls goroutines with it
	t.emitSigs()
	t.emitTypes()
	t.boxes = t.boxTable()
	t.emitConsts()
	t.emitStart()
	return t.write(out)
}

// guard turns a crash of the translator into a problem that names the place in the Go code.
func (t *Translator) guard(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			where := what
			if t.at.IsValid() {
				where = t.prog.Fset.Position(t.at).String()
			}
			t.problems[fmt.Sprintf("CRASH in %s at %s: %v", what, where, r)]++
			if os.Getenv("GO2BLOOD_TRACE") != "" {
				panic(r)
			}
		}
	}()
	t.at = token.NoPos
	f()
}

func (t *Translator) write(out string) error {
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	paths := make([]string, 0, len(t.files))
	for path := range t.files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		f := t.files[path]
		full := filepath.Join(out, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			return err
		}
		text := "// Generated by tools/go2blood. Do not edit.\nnamespace " + f.ns + "\n" + f.body.String()
		if err := os.WriteFile(full, []byte(text), 0o666); err != nil {
			return err
		}
	}
	return nil
}

// funcName gives the Blood name of a function instance, with its namespace. A method of a struct is a
// companion of its value type or of its handle type.
func (t *Translator) funcName(fn *types.Func, args []types.Type, recv types.Type) (ns, name string) {
	ns = namespace(fn.Pkg().Path())
	key := t.reach.funcKey(fn)
	suffix := ""
	for _, a := range args {
		key += "," + t.prog.typeKey(a)
		suffix += "_" + t.short(a)
	}
	if recv != nil {
		ptr := ""
		r := types.Unalias(recv)
		if p, ok := r.(*types.Pointer); ok {
			ptr, r = "Ptr", types.Unalias(p.Elem())
		}
		if s := t.structOf(r); s != nil {
			name := escape(clip(fn.Name() + suffix))
			if name == "clone" {
				name = "clone_" // every Blood type has a clone
			}
			return s.ns, s.name + ptr + "." + name
		}
		return ns, t.names.get(ns, clip(t.short(recv)+"_"+fn.Name()+suffix), "func "+key+" "+t.prog.typeKey(recv))
	}
	return ns, escape(t.names.get(ns, clip(fn.Name()+suffix), "func "+key))
}

// typeID numbers the types that are stored in interfaces.
func (t *Translator) typeID(typ types.Type) int {
	key := t.prog.typeKey(typ)
	if id, ok := t.typeIDs[key]; ok {
		return id
	}
	t.typeList = append(t.typeList, types.Unalias(typ))
	t.typeIDs[key] = len(t.typeList)
	return len(t.typeList)
}

// How an interface holds a value: a handle, plain bits, or a handle to a copy.
type boxing int

const (
	boxHandle boxing = iota
	boxBits
	boxCopy
)

func (t *Translator) boxing(typ types.Type) boxing {
	switch u := typ.Underlying().(type) {
	case *types.Pointer, *types.Map, *types.Chan:
		return boxHandle
	case *types.Basic:
		if u.Kind() == types.UnsafePointer {
			return boxHandle
		}
		if isComplex(u) {
			return boxCopy
		}
		return boxBits
	}
	return boxCopy
}

func isMap(t types.Type) bool {
	_, ok := t.Underlying().(*types.Map)
	return ok
}

// toIface wraps a value of a concrete type in an interface.
func (t *Translator) toIface(typ types.Type, value string) string {
	id := t.typeID(typ)
	switch t.boxing(typ) {
	case boxHandle:
		if isMap(typ) {
			return fmt.Sprintf("rt.Iface { t: %d, k: 4, d: %s.h.to_u64() }", id, paren(value))
		}
		return fmt.Sprintf("rt.Iface { t: %d, d: %s.h.to_u64() }", id, paren(value))
	case boxBits:
		u := typ.Underlying().(*types.Basic)
		switch {
		case u.Info()&types.IsString != 0:
			return fmt.Sprintf("rt.Iface { t: %d, k: 1, d: %s.v }", id, paren(value))
		case u.Info()&types.IsBoolean != 0:
			return fmt.Sprintf("rt.Iface { t: %d, d: gen.bool_bits(%s) }", id, value)
		case u.Info()&types.IsFloat != 0:
			return fmt.Sprintf("rt.Iface { t: %d, k: 2, d: std.f64.to_bits(%s) }", id, convertNumber(value, t.typ(typ), "f64"))
		}
		return fmt.Sprintf("rt.Iface { t: %d, d: %s }", id, convertNumber(value, t.typ(typ), "u64"))
	}
	return fmt.Sprintf("rt.Iface { t: %d, k: 3, d: rt.Ptr.new<%s>(%s).h.to_u64() }", id, t.typ(typ), value)
}

// fromIface reads the value of a concrete type out of an interface whose type was checked.
func (t *Translator) fromIface(typ types.Type, iface string) string {
	switch t.boxing(typ) {
	case boxHandle:
		return fmt.Sprintf("%s { h: %s.d.to_u32() }", t.typ(typ), iface)
	case boxBits:
		u := typ.Underlying().(*types.Basic)
		switch {
		case u.Info()&types.IsString != 0:
			return fmt.Sprintf("rt.Str { v: %s.d }", iface)
		case u.Info()&types.IsBoolean != 0:
			return iface + ".d != 0"
		case u.Info()&types.IsFloat != 0:
			return convertNumber("std.f64.from_bits("+iface+".d)", "f64", t.typ(typ))
		}
		return convertNumber(iface+".d", "u64", t.typ(typ))
	}
	return fmt.Sprintf("rt.load<%s>(%s.d * 8)", t.typ(typ), iface)
}

// sigOf finds the call function of a signature.
func (t *Translator) sigOf(s *types.Signature) *Sig {
	key := t.prog.typeKey(types.NewSignatureType(nil, nil, nil, s.Params(), s.Results(), false))
	if got := t.sigs[key]; got != nil {
		return got
	}
	name := "call"
	for v := range s.Params().Variables() {
		name += "_" + t.short(v.Type())
	}
	if s.Results().Len() > 0 {
		name += "__" + t.short(s.Results())
	}
	got := &Sig{name: t.names.get("gen", clip(name), "sig "+key), sig: s, ids: map[string]int{}}
	t.sigs[key] = got
	t.sigOrder = append(t.sigOrder, got)
	return got
}

// target adds a function to a signature and gives its number.
func (s *Sig) target(call string) int {
	if id, ok := s.ids[call]; ok {
		return id
	}
	s.targets = append(s.targets, call)
	s.ids[call] = len(s.targets)
	return len(s.targets)
}

// dispatch finds the function that calls a method of an interface.
func (t *Translator) dispatch(iface *types.Interface, fn *types.Func, sig *types.Signature) *Dispatch {
	key := t.prog.typeKey(iface) + "." + fn.Name()
	if d := t.methods[key]; d != nil {
		return d
	}
	d := &Dispatch{iface: iface, fn: fn, sig: sig}
	d.name = t.names.get("gen", "m_"+fn.Name(), "method "+key)
	t.methods[key] = d
	t.methodOrder = append(t.methodOrder, d)
	return d
}

// literal puts a string into the constant data and gives the name of its constant.
func (t *Translator) literal(s string) string {
	if s == "" {
		return "rt.Str { v: 0 }"
	}
	if name, ok := t.literals[s]; ok {
		return name
	}
	word := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s)
	if len(word) > 40 {
		word = word[:40]
	}
	if strings.Trim(word, "_") == "" {
		word = fmt.Sprintf("x%x", s[:min(len(s), 8)])
	}
	name := "lit." + t.names.get("lit", "s_"+word, "lit "+s)
	t.literals[s] = name
	t.literalOrder = append(t.literalOrder, s)
	t.static.addText(s)
	return name
}

func (t *Translator) constant(c *types.Const) string {
	if name, ok := t.consts[c]; ok {
		return name
	}
	ns := namespace(c.Pkg().Path())
	name := ns + "." + escape(t.names.get(ns, clipTo(c.Name(), 120), "const "+ns+"."+c.Name()))
	t.consts[c] = name
	t.constOrder = append(t.constOrder, c)
	return name
}

func (t *Translator) global(v *types.Var) string {
	if name, ok := t.globals[v]; ok {
		return name
	}
	ns := namespace(v.Pkg().Path())
	name := ns + "." + escape(t.names.get(ns, clipTo(v.Name(), 120), "var "+ns+"."+v.Name()))
	t.globals[v] = name
	return name
}

func comment(groups []*ast.CommentGroup) []string {
	var lines []string
	for _, g := range groups {
		for _, c := range g.List {
			text := c.Text
			if strings.HasPrefix(text, "//go:") || strings.HasPrefix(text, "//nolint") {
				continue
			}
			if strings.HasPrefix(text, "/*") {
				for line := range strings.Lines(strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")) {
					lines = append(lines, "// "+strings.TrimSpace(line))
				}
				continue
			}
			if strings.HasPrefix(text, "///") {
				text = "// " + text[2:] // three slashes document a declaration
			}
			lines = append(lines, strings.TrimRight(text, " \t"))
		}
	}
	return lines
}
