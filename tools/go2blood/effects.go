package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// A package variable that nobody reads is left out with the code that computes it, unless that code does
// something that the rest of the program can see. This looks for such code in Go terms: storing to a package
// variable, or through a pointer in a function that can get at one, and calls that it can't look into.
type effects struct {
	r     *Reach
	known map[*types.Func]bool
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

func (e *effects) function(fn *types.Func) bool {
	fn = fn.Origin()
	if known, ok := e.known[fn]; ok {
		return known // or it calls itself
	}
	e.known[fn] = false
	pkg := e.r.prog.Packages[fn.Pkg().Path()]
	decl := e.r.decls[fn]
	if _, skipped := e.r.skip[e.r.funcKey(fn)]; skipped {
		return false // natives in rt only read
	}
	if pkg == nil || pkg.Info == nil || decl == nil || decl.Body == nil {
		return false
	}
	e.known[fn] = e.visible(pkg.Info, decl.Body)
	return e.known[fn]
}

func (e *effects) visible(info *types.Info, root ast.Node) bool {
	found, stores, global := false, false, false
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
				found = found || isGlobal(y)
				return
			case *ast.SelectorExpr:
				if info.Selections[y] == nil {
					found = found || isGlobal(y.Sel)
					return
				}
				stores = stores || isPointer(info.TypeOf(y.X))
				x = y.X
			case *ast.IndexExpr:
				if _, ok := info.TypeOf(y.X).Underlying().(*types.Array); !ok {
					stores = true
				}
				x = y.X
			case *ast.StarExpr:
				stores = true
				x = y.X
			default:
				return
			}
		}
	}
	ast.Inspect(root, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return n == root // it runs when it is called
		case *ast.AssignStmt:
			for _, x := range n.Lhs {
				store(x)
			}
		case *ast.IncDecStmt:
			store(n.X)
		case *ast.GoStmt, *ast.SendStmt:
			found = true
		case *ast.UnaryExpr:
			found = found || n.Op == token.ARROW
		case *ast.Ident:
			global = global || isGlobal(n)
		case *ast.CallExpr:
			fun := ast.Unparen(n.Fun)
			if info.Types[fun].IsType() {
				return true
			}
			if name := builtinName(info, fun); name != "" {
				stores = stores || name == "delete" || name == "clear" || name == "copy"
				found = found || name == "print" || name == "println" || name == "close"
				return true
			}
			if x, ok := fun.(*ast.IndexExpr); ok {
				fun = x.X
			}
			var id *ast.Ident
			switch f := fun.(type) {
			case *ast.Ident:
				id = f
			case *ast.SelectorExpr:
				id = f.Sel
			case *ast.FuncLit:
				found = found || e.visible(info, f.Body)
				return true
			default:
				found = true
				return false
			}
			fn, ok := info.Uses[id].(*types.Func)
			if !ok || fn.Pkg() == nil || fn.Signature().Recv() != nil && types.IsInterface(fn.Signature().Recv().Type()) {
				found = true // a function value or an interface: it can be anything
				return false
			}
			found = found || e.function(fn)
		}
		return !found
	})
	return found || stores && global
}
