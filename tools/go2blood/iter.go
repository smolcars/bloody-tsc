package main

import (
	"go/ast"
	"go/token"
	"go/types"
)

// plainLoops turns loops over the iterators of slices and maps into loops over the slice or map itself:
//
//	for i, x := range slices.All(s)         for i, x := range s
//	for x := range slices.Values(s)         for _, x := range s
//	for i, x := range slices.Backward(s)    the same, and prog.backward says that it counts down
//	for k := range maps.Keys(m)             for k := range m
//	for v := range maps.Values(m)           for _, v := range m
//
// Go's compiler gets there by putting the iterator and the body into the loop. We would make two
// function values for each loop.
func (p *Program) plainLoops(pkg *Package) {
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			s, ok := n.(*ast.RangeStmt)
			if !ok {
				return true
			}
			call, ok := ast.Unparen(s.X).(*ast.CallExpr)
			if !ok || len(call.Args) != 1 || s.Tok == token.ASSIGN {
				return true // with "=" it matters that the iterator reads the values first
			}
			sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
			if !ok {
				return true
			}
			callee, ok := pkg.Info.Uses[sel.Sel].(*types.Func)
			if !ok || callee.Pkg() == nil || callee.Signature().Recv() != nil {
				return true
			}
			switch callee.Pkg().Path() + "." + callee.Name() {
			case "slices.All", "maps.All", "maps.Keys":
			case "slices.Values", "maps.Values":
				if s.Key != nil {
					s.Key, s.Value = &ast.Ident{NamePos: s.Key.Pos(), Name: "_"}, s.Key
				}
			case "slices.Backward":
				p.backward[s] = true
			default:
				return true
			}
			s.X = call.Args[0]
			return true
		})
	}
}
