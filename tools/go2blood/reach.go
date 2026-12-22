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
	Recv  types.Type // receiver type of this instance, or nil
}

// Reach finds what the roots can call. A method behind an interface counts as called when the
// interface method is called and a type that implements the interface appears in reached code.
type Reach struct {
	prog *Program
	skip map[string]bool // functions that Blood code replaces: their bodies are not followed

	Funcs     map[string]*Func
	FuncOrder []*Func
	Vars      map[*types.Var]*VarInit
	VarOrder  []*types.Var
	Externs   map[string]int // functions and methods outside of the module, with the number of uses
	ExternPkg map[string]bool
	Skipped   map[string]bool

	decls    map[*types.Func]*ast.FuncDecl
	varInits map[*types.Var]*VarInit
	inits    map[*Package]bool

	types      map[string]types.Type // types with methods that appear in reached code
	typeOrder  []types.Type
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
}

func newReach(prog *Program, skip map[string]bool) *Reach {
	r := &Reach{
		prog: prog, skip: skip,
		Funcs: map[string]*Func{}, Vars: map[*types.Var]*VarInit{}, Externs: map[string]int{},
		ExternPkg: map[string]bool{}, Skipped: map[string]bool{},
		decls: map[*types.Func]*ast.FuncDecl{}, varInits: map[*types.Var]*VarInit{}, inits: map[*Package]bool{},
		types: map[string]types.Type{}, ifaceCalls: map[string]*ifaceMethod{},
	}
	for _, p := range prog.Order {
		if !p.Module {
			continue
		}
		for _, f := range p.Files {
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					if obj, ok := p.Info.Defs[d.Name].(*types.Func); ok {
						r.decls[obj] = d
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
		before := len(r.Funcs) + len(r.Externs)
		for _, m := range r.callOrder {
			for _, t := range r.typeOrder {
				r.implement(m, t)
			}
		}
		if len(r.work) == 0 && before == len(r.Funcs)+len(r.Externs) {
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
			r.method(c, m.pkg, m.name)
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

func (r *Reach) method(t types.Type, pkg *types.Package, name string) {
	fn, args, iface := r.methodInstance(t, pkg, name)
	if iface != nil {
		r.ifaceMethod(iface, fn)
		return
	}
	r.fn(fn, args)
}

func (r *Reach) ifaceMethod(i *types.Interface, fn *types.Func) {
	key := r.prog.typeKey(i) + "." + fn.Name()
	if r.ifaceCalls[key] == nil {
		m := &ifaceMethod{i, fn.Name(), fn.Pkg()}
		r.ifaceCalls[key] = m
		r.callOrder = append(r.callOrder, m)
	}
}

// funcKey names a function without its type arguments: "checker.(*Checker).getTypeOfSymbol".
func (r *Reach) funcKey(fn *types.Func) string {
	pkg := ""
	if fn.Pkg() != nil {
		pkg = strings.TrimPrefix(strings.TrimPrefix(fn.Pkg().Path(), modulePath+"/"), "internal/")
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

// fn reaches one instance of a function or of a method. For a method, args are those of the receiver.
func (r *Reach) fn(fn *types.Func, args []types.Type) {
	key := r.funcKey(fn)
	pkg := r.prog.Packages[fn.Pkg().Path()]
	if !pkg.Module {
		r.Externs[key]++
		r.ExternPkg[pkg.Path] = true
		return
	}
	if r.skip[key] {
		r.Skipped[key] = true
		return
	}
	full := key
	if len(args) > 0 {
		parts := make([]string, len(args))
		for i, a := range args {
			parts[i] = r.prog.typeKey(a)
		}
		full += "[" + strings.Join(parts, ",") + "]"
	}
	if r.Funcs[full] != nil {
		return
	}
	decl := r.decls[fn]
	if decl == nil {
		panic("no declaration of " + full)
	}
	f := &Func{Key: full, Obj: fn, Decl: decl, Pkg: pkg}
	sig := fn.Signature()
	params := sig.TypeParams()
	if sig.Recv() != nil {
		params = sig.RecvTypeParams()
	}
	if params.Len() > 0 {
		f.Subst = Subst{}
		for i := range params.Len() {
			f.Subst[params.At(i)] = args[i]
		}
	}
	if sig.Recv() != nil {
		f.Recv = r.prog.apply(f.Subst, sig.Recv().Type())
	}
	r.Funcs[full] = f
	r.FuncOrder = append(r.FuncOrder, f)
	r.packageInits(pkg)
	if decl.Body != nil {
		r.work = append(r.work, func() { r.walk(pkg, f.Subst, decl.Body) })
	}
}

// packageInits reaches the init functions of a package once something in it is used.
func (r *Reach) packageInits(p *Package) {
	if r.inits[p] {
		return
	}
	r.inits[p] = true
	for _, f := range p.Files {
		for _, d := range f.Decls {
			if d, ok := d.(*ast.FuncDecl); ok && d.Recv == nil && d.Name.Name == "init" {
				r.work = append(r.work, func() { r.walk(p, nil, d.Body) })
			}
		}
	}
}

func (r *Reach) pkgVar(v *types.Var) {
	if _, ok := r.Vars[v]; ok {
		return
	}
	pkg := r.prog.Packages[v.Pkg().Path()]
	if !pkg.Module {
		r.Externs[v.Pkg().Path()+"."+v.Name()+" (var)"]++
		return
	}
	init := r.varInits[v]
	r.Vars[v] = init
	r.VarOrder = append(r.VarOrder, v)
	r.packageInits(pkg)
	if init.Value != nil {
		r.work = append(r.work, func() { r.walk(pkg, nil, init.Value) })
	}
}

func (r *Reach) typ(t types.Type) {
	if t == nil {
		return
	}
	t = types.Unalias(t)
	for {
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
			continue
		}
		break
	}
	n, ok := t.(*types.Named)
	if !ok {
		return
	}
	key := r.prog.typeKey(n)
	if r.types[key] != nil {
		return
	}
	r.types[key] = n
	r.typeOrder = append(r.typeOrder, n)
	// Code outside of the module calls the methods of its own interfaces.
	if i, ok := n.Underlying().(*types.Interface); ok && (n.Obj().Pkg() == nil || !isModule(n.Obj().Pkg().Path())) {
		for m := range i.Methods() {
			r.ifaceMethod(i, m)
		}
	}
	if s, ok := n.Underlying().(*types.Struct); ok && n.Obj().Pkg() != nil && isModule(n.Obj().Pkg().Path()) {
		for f := range s.Fields() {
			if f.Embedded() {
				r.typ(f.Type())
			}
		}
	}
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
			sel := info.Selections[n]
			if sel == nil {
				return true // a qualified name: the identifier says what it is
			}
			if sel.Kind() != types.FieldVal {
				r.method(r.prog.apply(s, sel.Recv()), sel.Obj().Pkg(), sel.Obj().Name())
			}
			r.walk(p, s, n.X)
			return false
		case *ast.Ident:
			switch obj := info.Uses[n].(type) {
			case *types.Func:
				if obj.Pkg() == nil {
					return true
				}
				var args []types.Type
				if inst, ok := info.Instances[n]; ok {
					for i := range inst.TypeArgs.Len() {
						args = append(args, r.prog.apply(s, inst.TypeArgs.At(i)))
					}
				}
				r.fn(obj.Origin(), args)
			case *types.Var:
				if obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope() {
					r.pkgVar(obj)
				}
			}
		}
		return true
	})
}

func (r *Reach) sortedExterns() []string {
	names := make([]string, 0, len(r.Externs))
	for name := range r.Externs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
