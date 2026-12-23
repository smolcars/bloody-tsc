package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// Go's compiler runs the calls of a statement first and reads memory after them: in
// "x.list = append(x.list, f())" the list is read when f is done. Code depends on it, so calls that
// would run after a read move into statements of their own.
type order struct {
	c     *fn
	calls []ast.Expr
	hoist int // this many calls move
}

// sequence prepares the expressions of one statement, in the order they are written.
func (c *fn) sequence(exprs ...ast.Expr) {
	o := order{c: c}
	pending := false
	for _, e := range exprs {
		if e != nil {
			pending = o.walk(e, pending) || pending
		}
	}
	c.hoistCalls(o)
}

// sequenceStore is sequence for assignments: the places are found first and written last.
func (c *fn) sequenceStore(places, values []ast.Expr) {
	o := order{c: c}
	pending := false
	for _, e := range places {
		pending = o.walkPlace(e, pending) || pending
	}
	for _, e := range values {
		pending = o.walk(e, pending) || pending
	}
	c.hoistCalls(o)
}

func (c *fn) hoistCalls(o order) {
	for _, e := range o.calls[:o.hoist] {
		if _, done := c.hoisted[e]; done {
			continue
		}
		text := c.value(e, true)
		name := c.tempName()
		c.pre = append(c.pre, "let "+name+" = "+text)
		if c.hoisted == nil {
			c.hoisted = map[ast.Expr]string{}
		}
		c.hoisted[e] = name
	}
}

// walk says if e reads memory that a later call could change.
func (o *order) walk(e ast.Expr, before bool) bool {
	e = ast.Unparen(e)
	info := o.c.info()
	if tv, ok := info.Types[e]; ok && (tv.Value != nil || tv.IsType() || tv.IsNil()) {
		return false
	}
	pending := before
	children := func(list ...ast.Expr) bool {
		reads := false
		for _, x := range list {
			if x != nil && o.walk(x, pending) {
				reads, pending = true, true
			}
		}
		return reads
	}
	switch e := e.(type) {
	case *ast.Ident:
		v, ok := info.ObjectOf(e).(*types.Var)
		if !ok {
			return false
		}
		if v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			return true
		}
		return o.c.lookup(v).boxed
	case *ast.SelectorExpr:
		sel := info.Selections[e]
		if sel == nil {
			_, isVar := info.Uses[e.Sel].(*types.Var)
			return isVar
		}
		reads := children(e.X)
		return reads || sel.Kind() == types.FieldVal && (sel.Indirect() || isPointer(o.c.typeOf(e.X)))
	case *ast.IndexExpr:
		if _, ok := o.c.typeOf(e.X).Underlying().(*types.Signature); ok {
			return false
		}
		reads := children(e.X, e.Index)
		if _, ok := o.c.typeOf(e.X).Underlying().(*types.Array); ok {
			return reads
		}
		return true
	case *ast.StarExpr:
		children(e.X)
		return true
	case *ast.UnaryExpr:
		if e.Op == token.ARROW {
			children(e.X)
			o.done(e, before)
			return false
		}
		if e.Op == token.AND {
			if _, ok := ast.Unparen(e.X).(*ast.CompositeLit); !ok {
				return o.walkPlace(e.X, before)
			}
		}
		return children(e.X)
	case *ast.BinaryExpr:
		if e.Op == token.LAND || e.Op == token.LOR {
			reads := children(e.X)
			if o.hasCall(e.Y) {
				o.done(e, before)
				return false
			}
			return reads || o.reads(e.Y)
		}
		return children(e.X, e.Y)
	case *ast.CompositeLit:
		reads := false
		for _, x := range e.Elts {
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				if _, isStruct := o.c.typeOf(e).Underlying().(*types.Struct); !isStruct && !isPointer(o.c.typeOf(e)) {
					reads = children(kv.Key) || reads
				}
				x = kv.Value
			}
			reads = children(x) || reads
		}
		return reads
	case *ast.SliceExpr:
		return children(e.X, e.Low, e.High, e.Max)
	case *ast.TypeAssertExpr:
		return children(e.X)
	case *ast.CallExpr:
		if info.Types[ast.Unparen(e.Fun)].IsType() {
			return children(e.Args...)
		}
		if id := builtinName(info, e.Fun); id != "" {
			reads := children(e.Args...)
			if id == "copy" || id == "append" { // these write
				o.done(e, before)
				return false
			}
			return reads || id == "len" || id == "cap"
		}
		if x, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr); ok {
			if sel := info.Selections[x]; sel != nil && sel.Kind() != types.FieldVal {
				children(x.X)
			} else {
				children(x)
			}
		} else {
			children(e.Fun)
		}
		if o.c.spreads(e) != nil { // the values get names before the function is called
			o.hoist = len(o.calls)
		}
		children(e.Args...)
		if t, ok := o.c.typeOf(e).(*types.Tuple); !ok || t.Len() == 1 {
			o.done(e, before)
		}
		return false
	}
	return false
}

// calls says if e runs code: then it can't be left out or moved.
func (c *fn) calls(e ast.Expr) bool {
	found := (&order{c: c}).hasCall(e)
	ast.Inspect(e, func(n ast.Node) bool {
		if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.ARROW {
			found = true
		}
		return !found
	})
	return found
}

// walkPlace is walk for something that is written or pointed to: its own value is not read.
func (o *order) walkPlace(e ast.Expr, before bool) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return false
	case *ast.SelectorExpr:
		if sel := o.c.info().Selections[x]; sel != nil && !isPointer(o.c.typeOf(x.X)) {
			return o.walkPlace(x.X, before)
		} else if sel != nil {
			return o.walk(x.X, before)
		}
		return false
	case *ast.IndexExpr:
		reads := false
		if _, ok := o.c.typeOf(x.X).Underlying().(*types.Array); ok {
			reads = o.walkPlace(x.X, before)
		} else {
			reads = o.walk(x.X, before)
		}
		return o.walk(x.Index, before || reads) || reads
	case *ast.StarExpr:
		return o.walk(x.X, before)
	}
	return o.walk(e, before)
}

func (o *order) done(e ast.Expr, before bool) {
	o.calls = append(o.calls, e)
	if before {
		o.hoist = len(o.calls)
	}
}

func (o *order) hasCall(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if !o.c.info().Types[ast.Unparen(n.Fun)].IsType() {
				name := builtinName(o.c.info(), n.Fun)
				found = found || name == "" || name == "copy" || name == "append"
			}
		}
		return !found
	})
	return found
}

func (o *order) reads(e ast.Expr) bool {
	probe := order{c: o.c}
	return probe.walk(e, false)
}

func isPointer(t types.Type) bool {
	_, ok := t.Underlying().(*types.Pointer)
	return ok
}

func builtinName(info *types.Info, fun ast.Expr) string {
	var id *ast.Ident
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return ""
	}
	if b, ok := info.Uses[id].(*types.Builtin); ok {
		return b.Name()
	}
	return ""
}

func (c *fn) where(n ast.Node) string {
	return fmt.Sprint(c.t.prog.Fset.Position(n.Pos()))
}
