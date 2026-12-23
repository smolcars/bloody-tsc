package main

import (
	"go/ast"
	"go/types"
)

// sortInits puts the packages in the order in which Go's linker initializes them: of those whose imports are done,
// the first one by path is next. A package without code to run, that imports only such packages, does not count.
func (p *Program) sortInits() {
	var order, wait []*Package
	runs := map[*Package]bool{}
	for _, q := range p.Order {
		runs[q] = q.runsCode()
		for _, i := range q.Types.Imports() {
			runs[q] = runs[q] || runs[p.Packages[i.Path()]]
		}
		if runs[q] {
			wait = append(wait, q)
		} else {
			order = append(order, q)
		}
	}
	for len(wait) > 0 {
		next := -1
		for i, q := range wait {
			ready := next < 0 || q.Path+"." < wait[next].Path+"."
			for _, dep := range q.Types.Imports() {
				ready = ready && !runs[p.Packages[dep.Path()]]
			}
			if ready {
				next = i
			}
		}
		runs[wait[next]] = false
		order = append(order, wait[next])
		wait = append(wait[:next], wait[next+1:]...)
	}
	p.Order = order
}

// runsCode says if a package has something to initialize that is not constant data.
func (p *Package) runsCode() bool {
	for _, f := range p.Files {
		for _, d := range f.Decls {
			if isInit(d) && len(d.(*ast.FuncDecl).Body.List) > 0 {
				return true
			}
		}
	}
	found := false
	for _, init := range p.Info.InitOrder {
		ast.Inspect(init.Rhs, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				found = found || p.Info.Types[n].Value == nil && !p.Info.Types[n.Fun].IsType()
			case *ast.CompositeLit:
				found = found || isMap(p.Info.TypeOf(n))
			case *ast.Ident:
				v, ok := p.Info.Uses[n].(*types.Var)
				found = found || ok && v.Pkg() != p.Types && v.Pkg() != nil && v.Parent() == v.Pkg().Scope()
			}
			return !found
		})
	}
	return found
}
