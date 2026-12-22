package main

import "go/ast"

// deferList is the variable with the deferred calls of a function that cannot use Blood's defer, which
// runs once and at the end of its block. Such a function collects its calls and runs them at the end, the
// last one first.
const deferList = "defers_"

// needsDeferList says if a function has a defer in a loop, or one in a block after one that is not. A
// defer in a block becomes one at the top of the function, so the other would run before it.
func needsDeferList(body *ast.BlockStmt) bool {
	found, before := false, false
	var walk func(n ast.Node, inLoop bool)
	walk = func(n ast.Node, inLoop bool) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch m := m.(type) {
			case *ast.FuncLit:
				return false
			case *ast.DeferStmt:
				found = found || inLoop || before
			case *ast.ForStmt:
				walk(m.Body, true)
				return false
			case *ast.RangeStmt:
				walk(m.Body, true)
				return false
			}
			return !found
		})
	}
	for _, s := range body.List {
		if _, ok := s.(*ast.DeferStmt); ok {
			before = true
		} else {
			walk(s, false)
		}
	}
	return found
}

func (c *fn) startDeferList() {
	if c.catching {
		return // the list is in the runtime: see recover.go
	}
	c.deferred = append(c.deferred,
		"let "+deferList+" = rt.Slice.nil<rt.Func>()",
		"defer { let i_ = "+deferList+".len(); while i_ > 0 { i_ -= 1; gen.call("+deferList+".at(i_)) } }")
}

func (c *fn) addToDeferList(s *ast.DeferStmt) {
	if c.catching {
		c.emit("rt.catch_defer(%s)", c.thunk(s.Call))
		return
	}
	c.emit("%s = %s.push(%s)", deferList, deferList, c.thunk(s.Call))
}
