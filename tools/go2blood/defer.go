package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// In a program that recovers from panics somewhere, the runtime keeps the deferred calls of all functions: see
// rt/recover.blood. In others a panic is the end of the program, without them, and defer costs nothing:
//
// Blood's defer runs at the end of its block. One in the outer block of a function is a Blood defer. One
// in an inner block is registered in front of the outer statement it is in, with a flag that says if
// it was reached. One that can run many times goes on a list that the function works off at its end.

// listsDefers says if a function needs such a list, and if a loop over a function adds to it.
func (c *fn) listsDefers(body *ast.BlockStmt) (hasDefer, list, captured bool) {
	hasGoto, once := false, map[*ast.DeferStmt]bool{}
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
				once[m] = !inLoop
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
	if !hasGoto {
		c.deferOnce = once
	}
	return hasDefer, list || hasGoto && hasDefer, captured
}

func (c *fn) startDeferList(body *ast.BlockStmt) {
	hasDefer, list, captured := c.listsDefers(body)
	if hasDefer && c.t.reach.catches {
		c.line("let mark_ = rt.defer_mark()")
		c.ends = append(c.ends, "rt.defer_end(mark_)")
		list = captured
	}
	c.bloodDefers = hasDefer && !c.t.reach.catches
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
	if c.t.reach.catches {
		c.line("rt.defer_list(defers_)")
		return
	}
	c.line("defer { let i_ = %s.len(); while i_ > 0 { i_ -= 1; gen.call(%[1]s.at(i_)) } }", c.load(c.varPlace(c.deferList)))
}

// addToDeferList reports whether the function keeps a list of its deferred calls.
func (c *fn) addToDeferList(s *ast.DeferStmt) bool {
	owner := c.owner()
	if owner.deferList == nil && !c.t.reach.catches {
		return false
	}
	call := c.thunk(s.Call)
	if c.t.reach.recovers(c.info(), s.Call.Fun) {
		call = "rt.recovering(" + call + ")"
	}
	if owner.deferList == nil {
		c.emit("rt.defer_call(%s)", call)
		return true
	}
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
