package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// Go's compiler has two kinds of operations. Some it finishes where they stand, from left to right: calls,
// receives, && and ||, append, len, slicing, assertions, copies into interfaces. All others wait for the end of
// the statement: reading variables and memory, arithmetic, comparing. In "x.list = append(x.list, f())" the list
// is read when f is done, and "g(x.n, len(x.list), f())" has the length from before f, and the number from after
// it. Code depends on that. The compiler does it in cmd/compile/internal/walk/order.go.
//
// Blood goes from left to right. So a call that would run after something that Go does later moves into a
// statement of its own, with everything that Go finishes before it.
type order struct {
	c        *fn
	finished []ast.Expr // in Go's order
	hoist    int        // this many of them move
	late     need       // of what is left for the end so far
	deferred ast.Expr   // the call of a defer or go statement
}

// need says why it matters when something is done. 0 is a value that is the same at any time.
type need uint8

const (
	reads  need = 1 << iota // memory that code can change
	panics                  // perhaps, and then code that comes later doesn't run. Nil pointers don't: they read zeros
)

// sequence prepares the expressions of one statement, in the order they are written.
func (c *fn) sequence(exprs ...ast.Expr) { c.sequenceTo(nil, exprs...) }

// sequenceTo is sequence for values that go to places of these types.
func (c *fn) sequenceTo(to []types.Type, values ...ast.Expr) {
	o := order{c: c}
	o.values(values, to)
	c.hoistCalls(o)
}

// sequenceStore is sequence for assignments: the places are found first and written last.
func (c *fn) sequenceStore(places, values []ast.Expr) {
	o := order{c: c}
	to := make([]types.Type, len(values))
	for i, e := range places {
		o.late |= o.place(e)
		if len(places) == len(values) && !isBlankIdent(e) {
			to[i] = c.typeOf(e)
		}
	}
	o.values(values, to)
	c.hoistCalls(o)
}

// sequenceLater is sequence for the call of a defer or go statement: only its operands are for now.
func (c *fn) sequenceLater(call *ast.CallExpr) {
	o := order{c: c, deferred: call}
	o.walk(call)
	c.hoistCalls(o)
}

func (c *fn) hoistCalls(o order) {
	for _, e := range o.finished[:o.hoist] {
		if _, done := c.hoisted[e]; done {
			continue
		}
		text := c.value(e, true)
		name := c.tempName()
		typ := ""
		if _, ok := c.typeOf(e).Underlying().(*types.Array); ok { // Blood may not find the type of [1, 2]
			typ = ": " + c.t.typ(c.typeOf(e))
		}
		c.pre = append(c.pre, "let "+name+typ+" = "+text)
		if c.hoisted == nil {
			c.hoisted = map[ast.Expr]string{}
		}
		c.hoisted[e] = name
	}
}

// finish notes an operation that Go finishes here. If it changes something, it can't stay behind what Go does
// later.
func (o *order) finish(e ast.Expr, n need, changes bool) need {
	if n == 0 && !changes {
		return 0
	}
	o.finished = append(o.finished, ast.Unparen(e))
	if changes && o.late != 0 {
		o.hoist = len(o.finished)
	}
	return 0
}

// values goes through operands from left to right. An interface among the types in to gets a copy.
func (o *order) values(list []ast.Expr, to []types.Type) need {
	before, all := o.late, need(0)
	for i, e := range list {
		if e == nil {
			continue
		}
		n := o.walk(e)
		if i < len(to) && to[i] != nil && types.IsInterface(to[i]) {
			n = o.copied(e, n)
		}
		all |= n
		o.late |= n
	}
	o.late = before
	return all
}

func (o *order) all(list ...ast.Expr) need { return o.values(list, nil) }

// copied is for a value that Go passes by its address: it copies what has none.
func (o *order) copied(e ast.Expr, n need) need {
	tv := o.c.info().Types[ast.Unparen(e)]
	if n == 0 || tv.Addressable() || types.IsInterface(o.c.typeOf(e)) || !passedByAddress(o.c.typeOf(e)) {
		return n
	}
	return o.finish(e, n, false)
}

// passedByAddress says which values Go converts to an interface by their address. The others have functions
// that take the value.
func passedByAddress(t types.Type) bool {
	t = soleComponent(t)
	if _, ok := t.(*types.Slice); ok {
		return false
	}
	b, ok := t.(*types.Basic)
	return !ok || b.Kind() == types.UnsafePointer || b.Info()&types.IsString == 0 && goSizes.Sizeof(b) != 2 && goSizes.Sizeof(b) != 4 && goSizes.Sizeof(b) != 8
}

var goSizes = types.SizesFor("gc", "amd64")

func soleComponent(t types.Type) types.Type {
	for {
		t = t.Underlying()
		if s, ok := t.(*types.Struct); ok && s.NumFields() == 1 {
			t = s.Field(0).Type()
		} else if a, ok := t.(*types.Array); ok && a.Len() == 1 {
			t = a.Elem()
		} else {
			return t
		}
	}
}

// isWord says that an interface holds the value itself, for Go.
func isWord(t types.Type) bool {
	switch t := soleComponent(t).(type) {
	case *types.Pointer, *types.Chan, *types.Map, *types.Signature:
		return true
	case *types.Basic:
		return t.Kind() == types.UnsafePointer
	}
	return false
}

// walk gives what the part of e needs that waits for the end of the statement.
func (o *order) walk(e ast.Expr) need {
	e = ast.Unparen(e)
	info := o.c.info()
	if tv, ok := info.Types[e]; ok && (tv.Value != nil || tv.IsType() || tv.IsNil()) {
		return 0
	}
	switch e := e.(type) {
	case *ast.Ident:
		v, ok := info.ObjectOf(e).(*types.Var)
		if ok && (v.Pkg() != nil && v.Parent() == v.Pkg().Scope() || o.c.lookup(v).boxed) {
			return reads
		}
		return 0
	case *ast.SelectorExpr:
		sel := info.Selections[e]
		if sel == nil {
			if _, isVar := info.Uses[e.Sel].(*types.Var); isVar {
				return reads
			}
			return 0
		}
		if sel.Kind() != types.FieldVal {
			return o.receiver(e, sel)
		}
		n := o.all(e.X)
		if sel.Indirect() || isPointer(o.c.typeOf(e.X)) {
			n |= reads
		}
		return n
	case *ast.IndexExpr:
		switch t := o.c.typeOf(e.X).Underlying().(type) {
		case *types.Signature:
			return 0
		case *types.Map:
			n := o.mapIndex(e, t) | reads | panics
			if conv, ok := ast.Unparen(e.Index).(*ast.CallExpr); ok && isBytesToString(info, conv) {
				if _, pair := o.c.typeOf(e).(*types.Tuple); !pair {
					return o.finish(e, n, false)
				}
			}
			return n
		case *types.Array:
			n := o.all(e.X, e.Index)
			if o.c.constOf(e.Index) == nil {
				n |= panics
			}
			return n
		}
		return o.all(e.X, e.Index) | reads | panics
	case *ast.StarExpr:
		return o.all(e.X) | reads
	case *ast.UnaryExpr:
		switch e.Op {
		case token.ARROW:
			n := o.all(e.X)
			return o.finish(e, n, true)
		case token.AND:
			x := ast.Unparen(e.X)
			if _, ok := x.(*ast.CompositeLit); ok {
				break
			}
			return o.address(x)
		}
		return o.all(e.X)
	case *ast.BinaryExpr:
		return o.binary(e)
	case *ast.CompositeLit:
		return o.composite(e)
	case *ast.SliceExpr:
		x := o.place
		if _, ok := o.c.typeOf(e.X).Underlying().(*types.Array); !ok {
			x = func(e ast.Expr) need { return o.all(e) }
		}
		before := o.late
		n := x(e.X)
		o.late |= n
		n |= o.all(e.Low, e.High, e.Max)
		o.late = before
		if e.Low != nil || e.High != nil || isPointer(o.c.typeOf(e.X)) {
			n |= panics
		}
		return o.finish(e, n, false)
	case *ast.TypeAssertExpr:
		n := o.all(e.X)
		if _, pair := o.c.typeOf(e).(*types.Tuple); pair {
			return n
		}
		if isWord(o.c.typeOf(e)) {
			return n | panics
		}
		return o.finish(e, n|panics, false)
	case *ast.CallExpr:
		if info.Types[ast.Unparen(e.Fun)].IsType() {
			return o.conversion(e)
		}
		if name := builtinName(info, e.Fun); name != "" {
			return o.builtin(name, e)
		}
		return o.call(e)
	}
	return 0
}

func (o *order) binary(e *ast.BinaryExpr) need {
	switch e.Op {
	case token.LAND, token.LOR: // what is in Y has a sequence of its own: see fn.binary
		n := o.all(e.X)
		return o.finish(e, n|(&order{c: o.c}).walk(e.Y), o.c.calls(e.Y))
	case token.EQL, token.NEQ:
		x, y := o.c.typeOf(e.X), o.c.typeOf(e.Y)
		if types.IsInterface(x) || types.IsInterface(y) {
			n := o.values([]ast.Expr{e.X, e.Y}, []types.Type{y, x})
			if o.c.isNil(e.X) || o.c.isNil(e.Y) {
				return n
			}
			return n | panics
		}
		switch x.Underlying().(type) {
		case *types.Struct, *types.Array:
			before := o.late
			n := o.copied(e.X, o.walk(e.X))
			o.late |= n
			n |= o.copied(e.Y, o.walk(e.Y))
			o.late = before
			return n
		}
	}
	n := o.all(e.X, e.Y)
	if o.c.constOf(e.Y) == nil {
		switch e.Op {
		case token.QUO, token.REM:
			if o.c.isInteger(o.c.typeOf(e)) {
				n |= panics
			}
		case token.SHL, token.SHR:
			if b, ok := o.c.typeOf(e.Y).Underlying().(*types.Basic); ok && b.Info()&types.IsUnsigned == 0 {
				n |= panics
			}
		}
	}
	return n
}

func (o *order) composite(e *ast.CompositeLit) need {
	typ := o.c.typeOf(e)
	if ptr, ok := typ.Underlying().(*types.Pointer); ok { // &T left out inside of a slice or map
		typ = ptr.Elem()
	}
	values, to := make([]ast.Expr, len(e.Elts)), make([]types.Type, len(e.Elts))
	for i, x := range e.Elts {
		kv, hasKey := x.(*ast.KeyValueExpr)
		if hasKey {
			x = kv.Value
		}
		values[i] = x
		switch u := typ.Underlying().(type) {
		case *types.Struct:
			if hasKey {
				to[i] = o.c.typeOf(kv.Key)
			} else {
				to[i] = u.Field(i).Type()
			}
		case *types.Slice:
			to[i] = u.Elem()
		case *types.Array:
			to[i] = u.Elem()
		case *types.Map:
			to[i] = u.Elem()
			values = append(values, kv.Key)
		}
	}
	if _, ok := typ.Underlying().(*types.Map); ok { // each entry has a sequence of its own: see fn.composite
		return o.finish(e, (&order{c: o.c}).values(values, to), o.c.calls(e))
	}
	return o.values(values, to)
}

func (o *order) conversion(e *ast.CallExpr) need {
	from, to := o.c.typeOf(e.Args[0]).Underlying(), o.c.typeOf(e).Underlying()
	n := o.values(e.Args, []types.Type{to})
	_, isSlice := from.(*types.Slice)
	switch to.(type) {
	case *types.Slice:
		if !isSlice { // from a string
			return o.finish(e, n, false)
		}
	case *types.Basic:
		if isSlice { // to a string
			return n | reads
		}
	case *types.Array, *types.Pointer:
		if isSlice {
			return n | reads | panics
		}
	}
	return n
}

func (o *order) builtin(name string, e *ast.CallExpr) need {
	info := o.c.info()
	switch name {
	case "append":
		typ, args := o.c.typeOf(e), e.Args
		if e.Ellipsis.IsValid() {
			if size := o.c.zeros(args[1]); size != nil {
				args = []ast.Expr{args[0], size}
			}
			typ = types.Typ[types.Invalid]
		}
		to := make([]types.Type, len(args))
		if s, ok := typ.Underlying().(*types.Slice); ok {
			for i := range args[1:] {
				to[i+1] = s.Elem()
			}
		}
		return o.finish(e, o.values(args, to), true)
	case "copy", "recover":
		return o.finish(e, o.all(e.Args...), true)
	case "len", "cap":
		n := o.all(e.Args...)
		switch info.TypeOf(e.Args[0]).Underlying().(type) {
		case *types.Map, *types.Chan:
			n |= reads
		}
		return o.finish(e, n, false)
	case "make":
		n := o.all(e.Args[1:]...)
		for _, x := range e.Args[1:] {
			if o.c.constOf(x) == nil {
				n |= panics
			}
		}
		return o.finish(e, n, false)
	case "min", "max", "new", "complex", "real", "imag":
		return o.finish(e, o.all(e.Args...), false)
	case "panic":
		return o.values(e.Args, []types.Type{types.NewInterfaceType(nil, nil)})
	}
	return o.all(e.Args...) | panics // of package unsafe, or a statement
}

func (o *order) call(e *ast.CallExpr) need {
	before, fun := o.late, ast.Unparen(e.Fun)
	n := o.walk(fun)
	if o.deferred == e && o.isInterfaceMethod(fun) { // a nil is found before the arguments
		n |= panics
	}
	if o.c.spreads(e) != nil { // the values get names before the function is called
		o.hoist = len(o.finished)
		o.all(e.Args...)
	} else {
		o.late |= n
		sig := o.c.typeOf(fun).Underlying().(*types.Signature)
		to := make([]types.Type, len(e.Args))
		for i := range e.Args {
			if last := sig.Params().Len() - 1; sig.Variadic() && i >= last {
				if to[i] = sig.Params().At(last).Type(); !e.Ellipsis.IsValid() {
					to[i] = to[i].Underlying().(*types.Slice).Elem()
				}
			} else {
				to[i] = sig.Params().At(i).Type()
			}
		}
		o.values(e.Args, to)
	}
	o.late = before
	if o.deferred == e {
		return 0
	}
	if t, ok := o.c.typeOf(e).(*types.Tuple); !ok || t.Len() == 1 {
		o.finish(e, 0, true)
	}
	return 0
}

func (o *order) isInterfaceMethod(fun ast.Expr) bool {
	x, ok := fun.(*ast.SelectorExpr)
	if !ok || o.c.info().Selections[x] == nil || o.c.info().Selections[x].Kind() != types.MethodVal {
		return false
	}
	recv := o.c.info().Selections[x].Obj().(*types.Func).Signature().Recv()
	return recv != nil && types.IsInterface(recv.Type()) && types.IsInterface(o.c.typeOf(x.X))
}

// receiver is for x.M.
func (o *order) receiver(e *ast.SelectorExpr, sel *types.Selection) need {
	if sel.Kind() == types.MethodExpr {
		return 0
	}
	pointers := embeddedPointers(o.c.typeOf(e.X), sel)
	if isPointer(o.c.typeOf(e.X)) {
		pointers++
	}
	if isPointer(sel.Obj().(*types.Func).Signature().Recv().Type()) {
		if pointers == 0 {
			return o.address(e.X)
		}
		pointers-- // the last one is the receiver
	}
	n := o.all(e.X)
	if pointers > 0 {
		n |= reads
	}
	return n
}

// embeddedPointers counts those that x.f follows without saying so.
func embeddedPointers(t types.Type, sel *types.Selection) int {
	n, index := 0, sel.Index()
	for _, i := range index[:len(index)-1] {
		if p, ok := t.Underlying().(*types.Pointer); ok {
			t = p.Elem()
		}
		if t = t.Underlying().(*types.Struct).Field(i).Type(); isPointer(t) {
			n++
		}
	}
	return n
}

// address is for &x.
func (o *order) address(e ast.Expr) need {
	n := o.place(e)
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.SelectorExpr:
			e = x.X
			continue
		case *ast.IndexExpr:
			n |= panics
		}
		return n
	}
}

// mapIndex is for the operands of m[k].
func (o *order) mapIndex(e *ast.IndexExpr, m *types.Map) need {
	before := o.late
	n := o.all(e.X)
	o.late |= n
	n |= o.mapKey(e.Index, m)
	o.late = before
	return n
}

func (o *order) mapKey(e ast.Expr, m *types.Map) need {
	n := o.values([]ast.Expr{e}, []types.Type{m.Key()})
	// Go has fast functions for these keys, which take the value.
	fast := goSizes.Sizeof(m.Elem()) <= 128
	switch t := m.Key().Underlying().(type) {
	case *types.Basic:
		fast = fast && (t.Info()&types.IsString != 0 || t.Info()&types.IsInteger != 0 && goSizes.Sizeof(t) >= 4 || t.Kind() == types.UnsafePointer)
	case *types.Pointer, *types.Chan:
	default:
		fast = false
	}
	if tv := o.c.info().Types[ast.Unparen(e)]; !fast && n != 0 && !tv.Addressable() {
		return o.finish(e, n, false)
	}
	return n
}

// isBytesToString says if a call is string(b) for a slice b.
func isBytesToString(info *types.Info, e *ast.CallExpr) bool {
	if len(e.Args) != 1 || !info.Types[ast.Unparen(e.Fun)].IsType() {
		return false
	}
	_, isSlice := info.TypeOf(e.Args[0]).Underlying().(*types.Slice)
	b, ok := info.TypeOf(e).Underlying().(*types.Basic)
	return isSlice && ok && b.Info()&types.IsString != 0
}

// place is walk for something that is written or pointed to: its own value is not read.
func (o *order) place(e ast.Expr) need {
	info := o.c.info()
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return 0
	case *ast.SelectorExpr:
		sel := info.Selections[x]
		if sel == nil {
			return 0
		}
		n := need(0)
		if isPointer(o.c.typeOf(x.X)) {
			n = o.all(x.X)
		} else {
			n = o.place(x.X)
		}
		if embeddedPointers(o.c.typeOf(x.X), sel) > 0 {
			n |= reads
		}
		return n
	case *ast.IndexExpr:
		switch t := o.c.typeOf(x.X).Underlying().(type) {
		case *types.Map:
			return o.mapIndex(x, t)
		case *types.Array:
			before := o.late
			n := o.place(x.X)
			o.late |= n
			n |= o.all(x.Index)
			o.late = before
			if o.c.constOf(x.Index) == nil {
				n |= panics
			}
			return n
		}
		return o.all(x.X, x.Index)
	case *ast.StarExpr:
		return o.all(x.X)
	}
	return o.walk(e)
}

// calls says if e runs code: then it can't be left out or moved.
func (c *fn) calls(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.UnaryExpr:
			found = found || n.Op == token.ARROW
		case *ast.CallExpr:
			if !c.info().Types[ast.Unparen(n.Fun)].IsType() {
				name := builtinName(c.info(), n.Fun)
				found = found || name == "" || name == "copy" || name == "append" || name == "recover"
			}
		}
		return !found
	})
	return found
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
