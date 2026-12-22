package main

import "go/ast"

// deferList is the variable with the deferred calls of a function that has a defer in a loop. Blood's
// defer runs once, so such a function collects all its calls and runs them at the end, the last one first.
const deferList = "defers_"

// deferInLoop says if a function has a defer in a loop.
func deferInLoop(body *ast.BlockStmt) bool {
	found := false
	var walk func(n ast.Node, inLoop bool)
	walk = func(n ast.Node, inLoop bool) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch m := m.(type) {
			case *ast.FuncLit:
				return false
			case *ast.DeferStmt:
				found = found || inLoop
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
	walk(body, false)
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
