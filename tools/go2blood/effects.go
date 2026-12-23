package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A package variable that nobody reads is left out with the code that computes it, unless that code does
// something that the rest of the program can see. This looks for such code in Go terms: storing to a package
// variable, or through a pointer in code that can get at one, a panic, and calls that it can't look into. Of what
// can panic by itself, only a division counts: a program that fails at its start with a nil or an index is of no use.
type effects struct {
	r     *Reach
	known map[*types.Func]*effect
}

// effect is what a piece of code does itself, without the functions that it calls.
type effect struct {
	visible bool // in any case
	stores  bool // through a pointer: visible if it points to something in a package variable
	global  bool // it uses a package variable
	calls   []*types.Func
}

// unread reaches the variables of a package whose initializers must run although nothing reads them.
func (r *Reach) unread(p *Package) {
	if p.Info == nil {
		return
	}
	for _, init := range p.Info.InitOrder {
		if r.effects.visible(p.Info, init.Rhs) {
			r.pkgVar(init.Lhs[0])
		}
	}
}

// visible looks at a piece of code and all functions that it can call.
func (e *effects) visible(info *types.Info, root ast.Node) bool {
	all := e.of(info, root)
	seen := map[*types.Func]bool{}
	for i := 0; i < len(all.calls) && !all.visible; i++ {
		fn := all.calls[i].Origin()
		if seen[fn] {
			continue
		}
		seen[fn] = true
		f := e.function(fn)
		all.visible = all.visible || f.visible
		all.stores = all.stores || f.stores
		all.global = all.global || f.global
		all.calls = append(all.calls, f.calls...)
	}
	return all.visible || all.stores && all.global
}

func (e *effects) function(fn *types.Func) *effect {
	if known := e.known[fn]; known != nil {
		return known
	}
	f := &effect{}
	if _, skipped := e.r.skip[e.r.funcKey(fn)]; !skipped { // those only read
		decl := e.r.decls[fn]
		f.visible = decl == nil || decl.Body == nil // a function of the runtime
		if !f.visible {
			f = e.of(e.r.prog.Packages[fn.Pkg().Path()].Info, decl.Body)
		}
	}
	e.known[fn] = f
	return f
}

func (e *effects) of(info *types.Info, root ast.Node) *effect {
	f := &effect{}
	isGlobal := func(x ast.Expr) bool {
		id, ok := x.(*ast.Ident)
		if !ok {
			return false
		}
		v, ok := info.Uses[id].(*types.Var)
		return ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
	}
	store := func(x ast.Expr) {
		for {
			switch y := ast.Unparen(x).(type) {
			case *ast.Ident:
				f.visible = f.visible || isGlobal(y)
				return
			case *ast.SelectorExpr:
				if info.Selections[y] == nil {
					f.visible = f.visible || isGlobal(y.Sel)
					return
				}
				f.stores = f.stores || isPointer(info.TypeOf(y.X))
				x = y.X
			case *ast.IndexExpr:
				if _, ok := info.TypeOf(y.X).Underlying().(*types.Array); !ok {
					f.stores = true
				}
				x = y.X
			case *ast.StarExpr:
				f.stores = true
				x = y.X
			default:
				return
			}
		}
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // it runs when it is called
		case *ast.AssignStmt:
			for _, x := range n.Lhs {
				store(x)
			}
			if n.Tok == token.QUO_ASSIGN || n.Tok == token.REM_ASSIGN {
				f.visible = f.visible || divides(info, n.Lhs[0], n.Rhs[0])
			}
		case *ast.IncDecStmt:
			store(n.X)
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				store(n.Key)
				if n.Value != nil {
					store(n.Value)
				}
			}
			if _, ok := info.TypeOf(n.X).Underlying().(*types.Signature); ok {
				f.visible = true // a call of a function value
			}
		case *ast.BinaryExpr:
			f.visible = f.visible || (n.Op == token.QUO || n.Op == token.REM) && divides(info, n.X, n.Y)
		case *ast.GoStmt, *ast.SendStmt:
			f.visible = true
		case *ast.UnaryExpr:
			f.visible = f.visible || n.Op == token.ARROW
		case *ast.Ident:
			f.global = f.global || isGlobal(n)
		case *ast.CallExpr:
			fun := ast.Unparen(n.Fun)
			if info.Types[fun].IsType() {
				return true
			}
			if name := builtinName(info, fun); name != "" {
				f.stores = f.stores || name == "delete" || name == "clear" || name == "copy" || name == "append"
				f.visible = f.visible || name == "print" || name == "println" || name == "close" || name == "panic"
				return true
			}
			if x, ok := fun.(*ast.IndexExpr); ok {
				fun = x.X
			}
			var id *ast.Ident
			switch x := fun.(type) {
			case *ast.Ident:
				id = x
			case *ast.SelectorExpr:
				id = x.Sel
			case *ast.FuncLit:
				ast.Inspect(x.Body, visit)
				return true
			default:
				f.visible = true
				return false
			}
			fn, ok := info.Uses[id].(*types.Func)
			if !ok || fn.Pkg() == nil || fn.Signature().Recv() != nil && types.IsInterface(fn.Signature().Recv().Type()) {
				f.visible = true // a function value or an interface: it can be anything
				return false
			}
			f.calls = append(f.calls, fn)
		}
		return !f.visible
	}
	ast.Inspect(root, visit)
	return f
}

// divides says if x / y can panic.
func divides(info *types.Info, x, y ast.Expr) bool {
	b, ok := info.TypeOf(x).Underlying().(*types.Basic)
	return (!ok || b.Info()&types.IsInteger != 0) && info.Types[y].Value == nil
}
