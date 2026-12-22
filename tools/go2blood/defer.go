package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// Blood's defer runs at the end of its block. One in the outer block of a function is a Blood defer. One
// in an inner block is registered in front of the outer statement it is in, with a flag that says if
// it was reached. One that can run many times goes on a list that the function works off at its end.

// listsDefers says if a function needs such a list, and if a loop over a function adds to it.
func (c *fn) listsDefers(body *ast.BlockStmt) (list, captured bool) {
	hasGoto, hasDefer := false, false
	var walk func(n ast.Node, inLoop, inFunc bool)
	walk = func(n ast.Node, inLoop, inFunc bool) {
		ast.Inspect(n, func(m ast.Node) bool {
			switch m := m.(type) {
			case *ast.FuncLit:
				return false
			case *ast.BranchStmt:
				hasGoto = hasGoto || m.Tok == token.GOTO
			case *ast.DeferStmt:
				hasDefer = true
				list = list || inLoop
				captured = captured || inFunc
			case *ast.ForStmt:
				walk(m.Body, true, inFunc)
				return false
			case *ast.RangeStmt:
				_, overFunc := c.typeOf(m.X).Underlying().(*types.Signature)
				walk(m.Body, true, inFunc || overFunc)
				return false
			}
			return true
		})
	}
	walk(body, false, false)
	return list || hasGoto && hasDefer, captured
}

func (c *fn) startDeferList(body *ast.BlockStmt) {
	if c.catching {
		return // the list is in the runtime: see recover.go
	}
	list, captured := c.listsDefers(body)
	if !list {
		return
	}
	typ := types.NewSlice(types.NewSignatureType(nil, nil, nil, nil, nil, false))
	c.deferList = types.NewVar(token.NoPos, nil, "defers_", typ)
	c.locals[c.deferList] = &local{name: "defers_", typ: typ, boxed: captured}
	value := c.t.zero(typ)
	if captured {
		value = c.boxed(value, typ)
	}
	c.line("let defers_ = %s", value)
	c.line("defer { let i_ = %s.len(); while i_ > 0 { i_ -= 1; gen.call(%[1]s.at(i_)) } }", c.load(c.varPlace(c.deferList)))
}

// addToDeferList reports whether the function keeps a list of its deferred calls.
func (c *fn) addToDeferList(s *ast.DeferStmt) bool {
	owner := c
	for owner.yields != nil {
		owner = owner.yields.outer
	}
	if owner.catching {
		c.emit("rt.catch_defer(%s)", c.thunk(s.Call))
		return true
	}
	if owner.deferList == nil {
		return false
	}
	call := c.thunk(s.Call)
	p := c.varPlace(owner.deferList)
	c.emit("%s", c.store(p, c.load(p)+".push("+call+")"))
	return true
}

// declareDefers registers the deferred calls that were found inside of a statement of the outer block.
// The statement starts at an offset in the body.
func (c *fn) declareDefers(start int) {
	if len(c.maybeDefers) == 0 {
		return
	}
	text := c.body.String()
	c.body.Reset()
	c.body.WriteString(text[:start] + "    " + strings.Join(c.maybeDefers, "\n    ") + "\n" + text[start:])
	c.maybeDefers = nil
}
