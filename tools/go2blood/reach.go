package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// Func is one function to translate: a declaration with the types of one instance.
type Func struct {
	Key   string
	Obj   *types.Func // the generic origin
	Decl  *ast.FuncDecl
	Pkg   *Package
	Subst Subst
	Recv  types.Type   // receiver type of this instance, or nil
	Args  []types.Type // for the type parameters of the function itself, without those of the receiver
}

// Reach finds what the roots can call. A method behind an interface counts as called when the
// interface method is called and a type that implements the interface appears in reached code.
type Reach struct {
	prog *Program
	skip map[string]string // functions that Blood code replaces, with its name

	Funcs     map[string]*Func
	FuncOrder []*Func
	Vars      map[*types.Var]*VarInit
	VarOrder  []*types.Var
	Natives   map[string]int // functions without a body, with the number of uses
	Skipped   map[string]bool

	decls    map[*types.Func]*ast.FuncDecl
	varInits map[*types.Var]*VarInit
	inits    map[*Package]bool
	effects  effects
	catches  bool // whether a reached function has a deferred call that recovers: see recover.go

	types      map[string]types.Type // types with methods that appear in reached code
	typeOrder  []types.Type
	seen       map[types.Type]bool // all types that appear in reached code
	seenOrder  []types.Type
	typeTable  *types.Var // reflect.types, if it is reached: see rtti.go
	byName     []*byName  // what is looked up by name: see byname.go
	lookups    map[*ast.SelectorExpr]bool
	ifaceCalls map[string]*ifaceMethod
	callOrder  []*ifaceMethod
	work       []func()
}

// VarInit is the declaration of a package variable.
type VarInit struct {
	Pkg   *Package
	Names []*ast.Ident
	Value ast.Expr // nil when the variable starts as zero
}

type ifaceMethod struct {
	iface *types.Interface
	name  string
	pkg   *types.Package
	types int // how many of Reach.typeOrder it was compared with
}

func newReach(prog *Program, skip map[string]string) *Reach {
	r := &Reach{
		prog: prog, skip: skip,
		Funcs: map[string]*Func{}, Vars: map[*types.Var]*VarInit{}, Natives: map[string]int{},
		Skipped: map[string]bool{},
		decls:   map[*types.Func]*ast.FuncDecl{}, varInits: map[*types.Var]*VarInit{}, inits: map[*Package]bool{},
		lookups: map[*ast.SelectorExpr]bool{},
		types:   map[string]types.Type{}, seen: map[types.Type]bool{}, ifaceCalls: map[string]*ifaceMethod{},
	}
	r.effects = effects{r, map[*types.Func]*effect{}}
	for _, p := range prog.Order {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					if obj, ok := p.Info.Defs[d.Name].(*types.Func); ok {
						r.decls[obj] = d
						if directive(d, "//blood:") != "" {
							d.Body = nil // the body is for Go, when it runs the same test
						}
					}
				case *ast.GenDecl:
					for _, s := range d.Specs {
						if s, ok := s.(*ast.ValueSpec); ok {
							r.addVarSpec(p, s)
						}
					}
				}
			}
		}
	}
	return r
}

func (r *Reach) addVarSpec(p *Package, s *ast.ValueSpec) {
	for i, name := range s.Names {
		v, ok := p.Info.Defs[name].(*types.Var)
		if !ok {
			continue
		}
		init := &VarInit{Pkg: p, Names: []*ast.Ident{name}}
		if len(s.Values) == len(s.Names) {
			init.Value = s.Values[i]
		} else if len(s.Values) == 1 {
			init.Names, init.Value = s.Names, s.Values[0]
		}
		r.varInits[v] = init
	}
}

// root reaches a package-level function by name, such as "cmd/tsc.main".
func (r *Reach) root(name string) error {
	i := strings.LastIndexByte(name, '.')
	p := r.prog.Packages[modulePath+"/"+name[:i]]
	if p == nil {
		return fmt.Errorf("no package %s", name[:i])
	}
	if name[i+1:] == "*" {
		for _, n := range p.Types.Scope().Names() {
			obj := p.Types.Scope().Lookup(n)
			if fn, ok := obj.(*types.Func); ok && obj.Exported() && fn.Signature().TypeParams().Len() == 0 {
				r.fn(fn, nil)
			}
		}
		r.run()
		return nil
	}
	fn, ok := p.Types.Scope().Lookup(name[i+1:]).(*types.Func)
	if !ok {
		return fmt.Errorf("no function %s", name)
	}
	r.fn(fn, nil)
	r.run()
	return nil
}

func (r *Reach) run() {
	for {
		for len(r.work) > 0 {
			next := r.work[len(r.work)-1]
			r.work = r.work[:len(r.work)-1]
			next()
		}
		before := len(r.Funcs) + len(r.Natives)
		for _, m := range r.callOrder {
			fresh := r.typeOrder[m.types:]
			m.types = len(r.typeOrder)
			for _, t := range fresh {
				r.implement(m, t)
			}
		}
		r.reachByName()
		if len(r.work) == 0 && before == len(r.Funcs)+len(r.Natives) {
			return
		}
	}
}

func (r *Reach) implement(m *ifaceMethod, t types.Type) {
	if types.IsInterface(t) {
		return
	}
	for _, c := range []types.Type{t, types.NewPointer(t)} {
		if types.Implements(c, m.iface) {
			// A type with an error in it, from a package that is only half there, implements everything.
			if obj, _, _ := types.LookupFieldOrMethod(c, true, m.pkg, m.name); obj != nil {
				r.method(c, m.pkg, m.name, nil)
			}
			return
		}
	}
}

// methodInstance finds the method that a call on a value of type t runs, and the types of its instance.
// It gives nil for a method of an interface.
func (r *Reach) methodInstance(t types.Type, pkg *types.Package, name string) (*types.Func, []types.Type, *types.Interface) {
	obj, _, _ := types.LookupFieldOrMethod(t, true, pkg, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		panic(fmt.Sprintf("no method %s on %s", name, t))
	}
	recv := types.Unalias(fn.Signature().Recv().Type())
	if ptr, ok := recv.(*types.Pointer); ok {
		recv = types.Unalias(ptr.Elem())
	}
	if i, ok := recv.Underlying().(*types.Interface); ok {
		return fn, nil, i
	}
	named := recv.(*types.Named)
	args := make([]types.Type, named.TypeArgs().Len())
	for i := range args {
		args[i] = named.TypeArgs().At(i)
	}
	return fn.Origin(), args, nil
}

func (r *Reach) method(t types.Type, pkg *types.Package, name string, own []types.Type) {
	fn, args, iface := r.methodInstance(t, pkg, name)
	args = append(args, own...)
	if iface != nil {
		r.ifaceMethod(iface, fn)
		return
	}
	r.fn(fn, args)
}

func (r *Reach) ifaceMethod(i *types.Interface, fn *types.Func) {
	key := r.prog.typeKey(i) + "." + fn.Name()
	if r.ifaceCalls[key] == nil {
		m := &ifaceMethod{iface: i, name: fn.Name(), pkg: fn.Pkg()}
		r.ifaceCalls[key] = m
		r.callOrder = append(r.callOrder, m)
	}
}

// funcKey names a function without its type arguments: "checker.(*Checker).getTypeOfSymbol".
func (r *Reach) funcKey(fn *types.Func) string {
	pkg := ""
	if fn.Pkg() != nil {
		pkg = shortPath(fn.Pkg().Path())
	}
	recv := fn.Signature().Recv()
	if recv == nil {
		return pkg + "." + fn.Name()
	}
	t := types.Unalias(recv.Type())
	star := ""
	if p, ok := t.(*types.Pointer); ok {
		star, t = "*", types.Unalias(p.Elem())
	}
	name := "interface"
	if n, ok := t.(*types.Named); ok {
		name = n.Obj().Name()
	}
	return fmt.Sprintf("%s.(%s%s).%s", pkg, star, name, fn.Name())
}

// shortPath leaves out what all packages of TypeScript begin with.
func shortPath(pkg string) string {
	if rest, ok := strings.CutPrefix(pkg, modulePath+"/"); ok {
		return strings.TrimPrefix(rest, "internal/")
	}
	return pkg
}

func (r *Reach) instanceKey(fn *types.Func, args []types.Type) string {
	key := r.funcKey(fn)
	if len(args) == 0 {
		return key
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = r.prog.typeKey(a)
	}
	return key + "[" + strings.Join(parts, ",") + "]"
}

// fn reaches one instance of a function or of a method. For a method, args start with those of the receiver.
func (r *Reach) fn(fn *types.Func, args []types.Type) {
	key := r.funcKey(fn)
	pkg := r.prog.Packages[fn.Pkg().Path()]
	if _, ok := r.skip[key]; ok {
		r.Skipped[key] = true
		return
	}
	full := r.instanceKey(fn, args)
	if r.Funcs[full] != nil {
		return
	}
	decl := r.decls[fn]
	if decl == nil {
		panic("no declaration of " + full)
	}
	f := &Func{Key: full, Obj: fn, Decl: decl, Pkg: pkg}
	sig := fn.Signature()
	if len(args) > 0 {
		f.Subst = Subst{}
		n := sig.RecvTypeParams().Len()
		for i, a := range args {
			if i < n {
				f.Subst[sig.RecvTypeParams().At(i)] = a
			} else {
				f.Subst[sig.TypeParams().At(i-n)] = a
			}
		}
	}
	f.Args = args[sig.RecvTypeParams().Len():]
	if sig.Recv() != nil {
		f.Recv = r.prog.apply(f.Subst, sig.Recv().Type())
	}
	r.Funcs[full] = f
	r.FuncOrder = append(r.FuncOrder, f)
	r.packageInits(pkg)
	if decl.Body == nil {
		r.Natives[key]++
	} else {
		r.work = append(r.work, func() { r.walk(pkg, f.Subst, decl.Body) })
	}
}

// packageInits reaches what a package and those that it imports do when the program starts.
func (r *Reach) packageInits(p *Package) {
	if r.inits[p] {
		return
	}
	r.inits[p] = true
	for _, i := range p.Types.Imports() {
		r.packageInits(r.prog.Packages[i.Path()])
	}
	r.work = append(r.work, func() { r.unread(p) })
	for _, f := range p.Files {
		for _, d := range f.Decls {
			if isInit(d) {
				r.work = append(r.work, func() { r.walk(p, nil, d.(*ast.FuncDecl).Body) })
			}
		}
	}
}

// isInit says if a declaration is one of the package's init functions.
func isInit(d ast.Decl) bool {
	f, ok := d.(*ast.FuncDecl)
	return ok && f.Recv == nil && f.Name.Name == "init"
}

func (r *Reach) pkgVar(v *types.Var) {
	if _, ok := r.Vars[v]; ok {
		return
	}
	pkg := r.prog.Packages[v.Pkg().Path()]
	init := r.varInits[v]
	r.Vars[v] = init
	r.VarOrder = append(r.VarOrder, v)
	r.packageInits(pkg)
	if init.Value != nil {
		r.work = append(r.work, func() { r.walk(pkg, nil, init.Value) })
	}
	if v.Name() == "types" && pkg.Path == "reflect" {
		r.reflected(v)
	}
}

func (r *Reach) typ(t types.Type) {
	if t == nil {
		return
	}
	t = types.Unalias(t)
	if r.seen[t] || isGeneric(t) {
		return
	}
	r.seen[t] = true
	r.seenOrder = append(r.seenOrder, t)
	if r.typeTable != nil {
		for _, p := range parts(t) {
			r.typ(p)
		}
	}
	for {
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
			continue
		}
		break
	}
	n, ok := t.(*types.Named)
	if !ok || n.TypeParams().Len() > n.TypeArgs().Len() { // the name of a generic type alone
		return
	}
	key := r.prog.typeKey(n)
	if r.types[key] != nil {
		return
	}
	r.types[key] = n
	r.typeOrder = append(r.typeOrder, n)
	if s, ok := n.Underlying().(*types.Struct); ok {
		for f := range s.Fields() {
			if f.Embedded() {
				r.typ(f.Type())
			}
		}
	}
}

// instance gives the type arguments of a generic function where it is used.
func (r *Reach) instance(info *types.Info, s Subst, id *ast.Ident) []types.Type {
	inst, ok := info.Instances[id]
	if !ok {
		return nil
	}
	args := make([]types.Type, inst.TypeArgs.Len())
	for i := range args {
		args[i] = r.prog.apply(s, inst.TypeArgs.At(i))
	}
	return args
}

func (r *Reach) walk(p *Package, s Subst, root ast.Node) {
	info := p.Info
	ast.Inspect(root, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			if tv, ok := info.Types[e]; ok && tv.Type != nil {
				r.typ(r.prog.apply(s, tv.Type))
			}
		}
		switch n := n.(type) {
		case *ast.SelectorExpr:
			r.lookup(p, n, nil)
			sel := info.Selections[n]
			if sel == nil {
				return true // a qualified name: the identifier says what it is
			}
			if sel.Kind() != types.FieldVal {
				r.method(r.prog.apply(s, sel.Recv()), sel.Obj().Pkg(), sel.Obj().Name(), r.instance(info, s, n.Sel))
			}
			r.walk(p, s, n.X)
			return false
		case *ast.CallExpr:
			if sel, ok := ast.Unparen(n.Fun).(*ast.SelectorExpr); ok {
				r.lookup(p, sel, n)
			}
			switch builtinName(info, n.Fun) {
			case "recover":
				r.typ(r.prog.panicError())
			case "panic":
				if mayBeNil(r.prog.apply(s, info.TypeOf(n.Args[0]))) {
					r.typ(r.prog.nilError())
				}
			}
		case *ast.DeferStmt:
			r.catches = r.catches || r.recovers(info, n.Call.Fun)
		case *ast.Ident:
			switch obj := info.Uses[n].(type) {
			case *types.Func:
				if obj.Pkg() == nil {
					return true
				}
				r.fn(obj.Origin(), r.instance(info, s, n))
			case *types.Var:
				if obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope() {
					r.pkgVar(obj)
				}
			}
		}
		return true
	})
}

func (r *Reach) sortedNatives() []string {
	names := make([]string, 0, len(r.Natives))
	for name := range r.Natives {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
