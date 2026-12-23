package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// jump is a statement that break or continue can name: a loop or a switch in Go, a loop in Blood.
type jump struct {
	stmt   ast.Stmt
	label  string
	isLoop bool
	exits  map[int]bool // the values that exit gets
	// Set for the loop around a goto: a forward goto breaks out of it, a backward one continues.
	gotoLabel string
	exit      string // name of the variable that says why an inner loop ended, if one is needed
	post      func() // written before continue
	isBlood   bool   // Blood's break and continue see it
	closures  int    // the literal it is in; only for loops over functions
}

func (c *fn) stmts(list []ast.Stmt) {
	c.stmtRange(list, 0, len(list), gotoRegions(list))
}

// region is a part of a list of statements that a goto can leave: a forward goto jumps to the end, a
// backward one to the start.
type region struct {
	label    string
	from, to int
	back     bool
}

// gotoRegions finds the labels of a list that gotos in the same list jump to.
func gotoRegions(list []ast.Stmt) []region {
	var regions []region
	for i, s := range list {
		l, ok := s.(*ast.LabeledStmt)
		if !ok {
			continue
		}
		first, back := -1, false
		for k, s := range list {
			ast.Inspect(s, func(n ast.Node) bool {
				if _, ok := n.(*ast.FuncLit); ok {
					return false
				}
				if b, ok := n.(*ast.BranchStmt); ok && b.Tok == token.GOTO && b.Label.Name == l.Label.Name {
					if k >= i {
						back = true
					} else if first < 0 {
						first = k
					}
				}
				return true
			})
		}
		if first >= 0 {
			regions = append(regions, region{l.Label.Name, first, i, false})
		}
		if back {
			regions = append(regions, region{l.Label.Name, i, len(list), true})
		}
	}
	return regions
}

func (c *fn) stmtRange(list []ast.Stmt, from, to int, regions []region) {
	for i := from; i < to; i++ {
		// The longest region that starts here comes first, so that the others are inside of it.
		best := -1
		for k, r := range regions {
			if r.from == i && (best < 0 || r.to > regions[best].to) {
				best = k
			}
		}
		if best < 0 {
			start := c.body.Len()
			c.stmt(list[i], "")
			if c.depth == 1 && len(c.jumps) == 0 {
				c.declareDefers(start)
			}
			continue
		}
		r := regions[best]
		if r.to > to {
			c.t.problem(list[i].Pos(), "gotos that cross in %s", c.top.name)
		}
		j := c.enter(&jump{stmt: &ast.EmptyStmt{}, gotoLabel: r.label, isLoop: r.back, isBlood: true})
		c.line("loop {")
		c.depth++
		c.stmtRange(list, i, r.to, slices.Delete(slices.Clone(regions), best, best+1))
		c.line("break")
		c.depth--
		c.line("}")
		c.leave(j)
		i = r.to - 1
	}
}

func (c *fn) block(list []ast.Stmt, end token.Pos) {
	c.depth++
	c.stmts(list)
	c.writeComments(end)
	c.depth--
}

func (c *fn) stmt(s ast.Stmt, label string) {
	c.t.at = s.Pos()
	c.writeComments(s.Pos())
	hoisted := c.hoisted
	c.hoisted = nil
	defer func() { c.hoisted = hoisted }()
	switch s := s.(type) {
	case *ast.EmptyStmt:
	case *ast.LabeledStmt:
		c.stmt(s.Stmt, s.Label.Name)
	case *ast.BlockStmt:
		if label != "" {
			c.breakable(s, label, func() { c.stmts(s.List) })
			return
		}
		c.line("{")
		c.block(s.List, s.Rbrace)
		c.line("}")
	case *ast.ExprStmt:
		c.exprStmt(s.X)
	case *ast.AssignStmt:
		c.assign(s)
	case *ast.IncDecStmt:
		c.sequenceStore([]ast.Expr{s.X}, nil)
		p := c.pin(s.X)
		op := token.ADD
		if s.Tok == token.DEC {
			op = token.SUB
		}
		one := "1"
		if b := p.typ.Underlying().(*types.Basic); b.Info()&types.IsFloat != 0 {
			one = "1.0"
		}
		c.update(p, op, one)
	case *ast.DeclStmt:
		c.declStmt(s.Decl.(*ast.GenDecl))
	case *ast.ReturnStmt:
		c.returnStmt(s)
	case *ast.IfStmt:
		if label != "" {
			c.breakable(s, label, func() { c.ifStmt(s) })
			return
		}
		c.ifStmt(s)
	case *ast.SwitchStmt:
		c.switchStmt(s, label)
	case *ast.TypeSwitchStmt:
		c.typeSwitch(s, label)
	case *ast.SelectStmt:
		c.selectStmt(s, label)
	case *ast.ForStmt:
		c.forStmt(s, label)
	case *ast.RangeStmt:
		c.rangeStmt(s, label)
	case *ast.BranchStmt:
		c.branch(s)
	case *ast.DeferStmt:
		c.noRecoverBehind(s.Call)
		defer c.noFrame(!c.owner().deferOnce[s])()
		c.sequenceLater(s.Call)
		c.deferStmt(s)
	case *ast.GoStmt:
		defer c.noFrame(true)()
		c.sequenceLater(s.Call)
		c.emit("rt.go(%s)", c.thunk(s.Call))
	case *ast.SendStmt:
		elem := c.typeOf(s.Chan).Underlying().(*types.Chan).Elem()
		c.sequenceTo([]types.Type{nil, elem}, s.Chan, s.Value)
		c.emit("%s.send(%s)", paren(c.expr(s.Chan)), c.slot(s.Value, elem))
	default:
		panic(fmt.Sprintf("%s: %T", c.where(s), s))
	}
}

func (c *fn) exprStmt(e ast.Expr) {
	c.sequence(e)
	e = ast.Unparen(e)
	if _, done := c.hoisted[e]; done {
		c.flush()
		return
	}
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.ARROW {
		c.emit("let _ = %s", c.value(e, true))
		return
	}
	call := e.(*ast.CallExpr)
	text := c.call(call)
	returns := false
	if name := builtinName(c.info(), call.Fun); name == "copy" || name == "recover" {
		returns = true
	} else if name == "" {
		t := c.typeOf(call)
		tuple, ok := t.(*types.Tuple)
		returns = !ok || tuple.Len() > 0
	}
	if returns {
		text = "let _ = " + text
	}
	c.emit("%s", text)
}

// let declares a new variable with a value.
func (c *fn) let(v *types.Var, value string, typed bool) {
	l := c.declare(v)
	_, isArray := l.typ.Underlying().(*types.Array)
	switch {
	case l.boxed:
		c.emit("let %s = %s", l.name, c.variable(l, value))
	case typed || isArray: // Blood may not find the type of the elements of [1, 2]
		c.emit("let %s: %s = %s", l.name, c.t.typ(l.typ), value)
	default:
		c.emit("let %s = %s", l.name, value)
	}
}

func (c *fn) declStmt(d *ast.GenDecl) {
	if d.Tok != token.VAR {
		return
	}
	for _, spec := range d.Specs {
		s := spec.(*ast.ValueSpec)
		c.writeComments(s.Pos())
		if len(s.Values) == 1 && len(s.Names) > 1 {
			lhs := make([]ast.Expr, len(s.Names))
			for i, n := range s.Names {
				lhs[i] = n
			}
			c.assignMany(lhs, s.Values[0], true)
			continue
		}
		names := make([]ast.Expr, len(s.Names))
		to := make([]types.Type, len(s.Names))
		for i, n := range s.Names {
			names[i] = n
			if v := c.isNew(n); v != nil {
				to[i] = c.t.prog.apply(c.subst, v.Type())
			}
		}
		c.sequenceTo(to, s.Values...)
		values := make([]string, len(s.Values))
		if len(s.Values) > 1 && c.mentions(s.Values, names) { // of outer variables with these names
			for i, x := range s.Values {
				typ := to[i]
				if typ == nil {
					typ = types.Default(c.typeOf(x))
				}
				values[i] = c.tempName()
				c.emit("let %s: %s = %s", values[i], c.t.typ(typ), c.slot(x, typ))
			}
		}
		for i, name := range s.Names {
			v, _ := c.info().Defs[name].(*types.Var)
			if name.Name == "_" || v == nil {
				if len(s.Values) > 0 && values[i] == "" {
					c.emit("let _ = %s", c.expr(s.Values[i]))
				}
				continue
			}
			typ := to[i]
			if len(s.Values) > 0 && values[i] != "" {
				c.let(v, values[i], true)
			} else if len(s.Values) > 0 {
				c.let(v, c.slot(s.Values[i], typ), true)
			} else {
				c.let(v, c.t.zero(typ), true)
			}
		}
	}
}

func (c *fn) isNew(e ast.Expr) *types.Var {
	if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
		v, _ := c.info().Defs[id].(*types.Var)
		return v
	}
	return nil
}

func (c *fn) assign(s *ast.AssignStmt) {
	if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
		c.compound(s)
		return
	}
	if len(s.Lhs) > 1 && len(s.Rhs) == 1 {
		c.assignMany(s.Lhs, s.Rhs[0], s.Tok == token.DEFINE)
		return
	}
	if len(s.Lhs) > 1 {
		c.assignPairs(s)
		return
	}
	lhs, rhs := s.Lhs[0], s.Rhs[0]
	if s.Tok == token.DEFINE {
		if v := c.isNew(lhs); v != nil {
			c.sequence(rhs)
			typ := c.t.prog.apply(c.subst, v.Type())
			c.let(v, c.to(rhs, typ, true), false)
			return
		}
	}
	c.sequenceStore([]ast.Expr{lhs}, []ast.Expr{rhs})
	p := c.place(lhs)
	if p.kind == isBlank {
		typ := c.typeOf(rhs)
		if c.isNil(rhs) {
			return
		}
		c.emit("let _ = %s", c.to(rhs, types.Default(typ), true))
		return
	}
	c.emit("%s", c.store(p, c.slot(rhs, p.typ)))
}

// assignPairs writes a, b = x, y.
func (c *fn) assignPairs(s *ast.AssignStmt) {
	var places []ast.Expr
	fresh := true
	for _, l := range s.Lhs {
		if c.isNew(l) == nil && !isBlankIdent(l) {
			fresh = false
			places = append(places, l)
		}
	}
	c.sequenceStore(places, s.Rhs)
	if fresh && !c.mentions(s.Rhs, s.Lhs) {
		for i, l := range s.Lhs {
			if v := c.isNew(l); v != nil {
				c.let(v, c.to(s.Rhs[i], c.t.prog.apply(c.subst, v.Type()), true), false)
			} else {
				c.emit("let _ = %s", c.expr(s.Rhs[i]))
			}
		}
		return
	}
	targets := make([]place, len(s.Lhs))
	for i, l := range s.Lhs {
		if c.isNew(l) == nil && !isBlankIdent(l) {
			targets[i] = c.pin(l, s.Lhs[:i]...)
		}
	}
	names := make([]string, len(s.Rhs))
	for i, r := range s.Rhs {
		typ := targets[i].typ
		if v := c.isNew(s.Lhs[i]); v != nil {
			typ = c.t.prog.apply(c.subst, v.Type())
		}
		if typ == nil {
			typ = types.Default(c.typeOf(r))
		}
		names[i] = c.tempName()
		c.emit("let %s = %s", names[i], c.to(r, typ, true))
	}
	for i, l := range s.Lhs {
		if v := c.isNew(l); v != nil {
			c.let(v, names[i], false)
		} else if !isBlankIdent(l) {
			c.emit("%s", c.store(targets[i], names[i]))
		}
	}
}

func isBlankIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "_"
}

// mentions says if one of the new names appears in the values: x, y := y, x with outer variables.
func (c *fn) mentions(values, names []ast.Expr) bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n.(*ast.Ident).Name] = true
	}
	found := false
	for _, v := range values {
		ast.Inspect(v, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && set[id.Name] {
				found = true
			}
			return !found
		})
	}
	return found
}

// assignMany writes a, b = f() and the forms with ok.
func (c *fn) assignMany(lhs []ast.Expr, rhs ast.Expr, define bool) {
	var places []ast.Expr
	for _, l := range lhs {
		if c.isNew(l) == nil && !isBlankIdent(l) {
			places = append(places, l)
		}
	}
	// The places are found after the call: their own calls run before.
	o := order{c: c}
	for _, e := range places {
		o.late |= o.place(e)
	}
	o.hoist, o.late = len(o.finished), 0
	o.walk(rhs)
	c.hoistCalls(o)
	text, from := c.pair(rhs)
	direct := true
	names := make([]string, len(lhs))
	vars := make([]*types.Var, len(lhs))
	for i, l := range lhs {
		vars[i] = c.isNew(l)
		if vars[i] == nil && !isBlankIdent(l) {
			direct = false
		} else if v := vars[i]; v != nil && (c.vars.pointed[v] || c.vars.captured[v] && c.vars.assigned[v] || types.IsInterface(v.Type()) != types.IsInterface(from[i])) {
			direct = false
		}
	}
	for i, l := range lhs {
		switch {
		case isBlankIdent(l):
			names[i] = "_"
		case direct:
			names[i] = c.declare(vars[i]).name
		default:
			names[i] = c.tempName()
		}
	}
	c.emit("let (%s) = %s", strings.Join(names, ", "), text)
	if !direct {
		c.storeAll(lhs, names, from)
	}
}

// storeStmt is storeAll as a statement of its own: the calls in the places run before.
func (c *fn) storeStmt(lhs []ast.Expr, values []string, from []types.Type) {
	c.sequenceStore(lhs, nil)
	c.storeAll(lhs, values, from)
}

// storeAll assigns finished values to several places at once. Some of lhs can be nil or new variables.
func (c *fn) storeAll(lhs []ast.Expr, values []string, from []types.Type) {
	lhs = slices.Clone(lhs)
	for i, l := range lhs {
		if l == nil {
			lhs[i] = ast.NewIdent("_")
		}
	}
	targets := make([]place, len(lhs))
	for i, l := range lhs {
		if c.isNew(l) == nil && !isBlankIdent(l) {
			targets[i] = c.pin(l, lhs[:i]...)
		}
	}
	for i, l := range lhs {
		if v := c.isNew(l); v != nil {
			c.let(v, c.converted(values[i], from[i], c.t.prog.apply(c.subst, v.Type())), false)
		} else if !isBlankIdent(l) {
			c.emit("%s", c.store(targets[i], c.converted(values[i], from[i], targets[i].typ)))
		}
	}
}

// pair writes an expression that gives several values, and their types.
func (c *fn) pair(e ast.Expr) (string, []types.Type) {
	e = ast.Unparen(e)
	var from []types.Type
	switch t := c.typeOf(e).(type) {
	case *types.Tuple:
		for v := range t.Variables() {
			from = append(from, v.Type())
		}
	default:
		from = []types.Type{t, types.Typ[types.Bool]}
	}
	switch x := e.(type) {
	case *ast.IndexExpr:
		if m, ok := c.typeOf(x.X).Underlying().(*types.Map); ok {
			return paren(c.expr(x.X)) + ".get2(" + c.slot(x.Index, m.Key()) + ")", from
		}
	case *ast.TypeAssertExpr:
		return c.typeAssert2(x, from[0]), from
	case *ast.UnaryExpr:
		if x.Op == token.ARROW {
			return paren(c.expr(x.X)) + ".receive2()", from
		}
	}
	return c.value(e, true), from
}

var compoundOps = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.ADD, token.SUB_ASSIGN: token.SUB, token.MUL_ASSIGN: token.MUL,
	token.QUO_ASSIGN: token.QUO, token.REM_ASSIGN: token.REM, token.AND_ASSIGN: token.AND,
	token.OR_ASSIGN: token.OR, token.XOR_ASSIGN: token.XOR, token.SHL_ASSIGN: token.SHL,
	token.SHR_ASSIGN: token.SHR, token.AND_NOT_ASSIGN: token.AND_NOT,
}

func (c *fn) compound(s *ast.AssignStmt) {
	op := compoundOps[s.Tok]
	c.sequence(s.Lhs[0], s.Rhs[0])
	p := c.pin(s.Lhs[0])
	if op == token.SHL || op == token.SHR {
		c.emit("%s", c.store(p, c.shift(op, c.load(p), p.typ, s.Rhs[0])))
		return
	}
	if b, ok := p.typ.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		c.emit("%s", c.store(p, paren(c.load(p))+".concat("+c.expr(s.Rhs[0])+")"))
		return
	}
	c.update(p, op, c.slot(s.Rhs[0], p.typ))
}

func (c *fn) update(p place, op token.Token, y string) {
	if p.kind == inLocal && op != token.AND_NOT && !(c.isInteger(p.typ) && (op == token.QUO || op == token.REM)) {
		c.emit("%s %s= %s", p.text, op, y)
		return
	}
	c.emit("%s", c.store(p, c.arithTyped(op, c.load(p), y, p.typ)))
}

func (c *fn) returnStmt(s *ast.ReturnStmt) {
	res := c.owner().sig.Results()
	if len(s.Results) == res.Len() {
		c.sequenceTo(varTypes(res), s.Results...)
	} else {
		c.sequence(s.Results...)
	}
	switch {
	case len(s.Results) == 0:
		c.returnResults()
	case len(s.Results) == 1 && res.Len() > 1:
		text, from := c.pair(s.Results[0])
		same := true
		for i := range from {
			same = same && (types.IsInterface(from[i]) || !types.IsInterface(res.At(i).Type()))
		}
		if same && !c.outResults && c.yields == nil {
			c.emit("return %s", text)
			return
		}
		names := make([]string, len(from))
		values := make([]string, len(from))
		for i := range from {
			names[i] = c.tempName()
			values[i] = c.converted(names[i], from[i], res.At(i).Type())
		}
		c.emit("let (%s) = %s", strings.Join(names, ", "), text)
		c.returnValues(values)
	default:
		values := make([]string, len(s.Results))
		for i, r := range s.Results {
			values[i] = c.to(r, res.At(i).Type(), true)
		}
		c.returnValues(values)
	}
}

func (c *fn) returnValues(values []string) {
	if c.outResults || c.yields != nil {
		names := values
		if len(values) > 1 {
			names = make([]string, len(values))
			for i, v := range values {
				names[i] = c.tempName()
				c.emit("let %s = %s", names[i], v)
			}
		}
		for i, v := range c.owner().results {
			c.emit("%s", c.store(c.varPlace(v), names[i]))
		}
		c.returnResults()
		return
	}
	if len(values) == 1 {
		c.emit("return %s", values[0])
		return
	}
	c.emit("return (%s)", strings.Join(values, ", "))
}

// returnResults returns what is in the result variables, if there are any.
func (c *fn) returnResults() {
	switch {
	case c.yields != nil:
		c.yields.returns = true
		c.emit("%s", c.store(c.varPlace(c.yields.stateVar), "1"))
		c.line("return false")
	case c.outResults || len(c.results) == 0:
		c.emit("return")
	default:
		c.emit("return %s", c.namedResults())
	}
}

func (c *fn) namedResults() string {
	var list []string
	for _, v := range c.results {
		if l := c.locals[v]; l.boxed {
			list = append(list, c.load(c.deref(l.name, l.typ)))
		} else {
			list = append(list, l.name)
		}
	}
	if len(list) == 1 {
		return list[0]
	}
	return "(" + strings.Join(list, ", ") + ")"
}

func (c *fn) ifStmt(s *ast.IfStmt) {
	if s.Init != nil {
		c.line("{")
		c.depth++
		c.stmt(s.Init, "")
		defer func() { c.depth--; c.line("}") }()
	}
	c.sequence(s.Cond)
	c.emit("if %s {", c.cond(s.Cond))
	c.block(s.Body.List, s.Body.Rbrace)
	c.elseStmt(s.Else)
}

func (c *fn) elseStmt(s ast.Stmt) {
	switch e := s.(type) {
	case nil:
		c.line("}")
	case *ast.BlockStmt:
		c.line("} else {")
		c.block(e.List, e.Rbrace)
		c.line("}")
	case *ast.IfStmt:
		if e.Init == nil {
			c.sequence(e.Cond)
			cond := c.cond(e.Cond)
			if len(c.pre) == 0 {
				c.line("} else if %s {", cond)
				c.block(e.Body.List, e.Body.Rbrace)
				c.elseStmt(e.Else)
				return
			}
			c.line("} else {")
			c.depth++
			c.emit("if %s {", cond)
			c.block(e.Body.List, e.Body.Rbrace)
			c.elseStmt(e.Else)
			c.depth--
			c.line("}")
			return
		}
		c.line("} else {")
		c.depth++
		c.ifStmt(e)
		c.depth--
		c.line("}")
	}
}

// cond writes a condition. Blood would read a struct literal's brace as the start of the block.
func (c *fn) cond(e ast.Expr) string {
	text := c.expr(e)
	if hasBareBrace(text) {
		return "(" + text + ")"
	}
	return text
}

func hasBareBrace(text string) bool {
	depth := 0
	for _, r := range text {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case '{':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

// breakable writes statements that break can leave: a loop that runs once. The loop is left out when
// nothing breaks.
func (c *fn) breakable(s ast.Stmt, label string, write func()) {
	if !c.hasBreak(s, label) {
		c.jumps = append(c.jumps, &jump{stmt: s, label: label})
		write()
		c.jumps = c.jumps[:len(c.jumps)-1]
		return
	}
	j := c.enter(&jump{stmt: s, label: label, isBlood: true})
	c.line("loop {")
	c.depth++
	write()
	c.line("break")
	c.depth--
	c.line("}")
	c.leave(j)
}

// enter opens a Blood loop. If a statement inside jumps past it, a variable will say so.
func (c *fn) enter(j *jump) *jump {
	if j.gotoLabel != "" || c.jumpsPast(j.stmt, j.label) {
		j.exit, j.exits = c.tempName(), map[int]bool{}
		c.line("let %s: i64 = 0", j.exit)
	}
	c.jumps = append(c.jumps, j)
	return j
}

// leave continues the jumps that go further out than the loop that just ended.
func (c *fn) leave(j *jump) {
	c.jumps = c.jumps[:len(c.jumps)-1]
	if j.exit == "" {
		return
	}
	for i := len(c.jumps) - 1; i >= 0; i-- {
		to := c.jumps[i]
		if !to.isBlood {
			continue
		}
		// 2i+1 is break of the jump at i, 2i+2 is continue.
		for k, tok := range []token.Token{token.BREAK, token.CONTINUE} {
			if n := 2*i + 1 + k; j.exits[n] {
				c.line("if %s == %d {", j.exit, n)
				c.depth++
				c.jumpTo(i, tok)
				c.depth--
				c.line("}")
			}
		}
	}
}

// jumpTo writes a break or continue of the jump at index i from here.
func (c *fn) jumpTo(i int, tok token.Token) {
	inner := -1
	for k := len(c.jumps) - 1; k >= 0; k-- {
		if c.jumps[k].isBlood {
			inner = k
			break
		}
	}
	if inner != i {
		n := 2*i + 1
		if tok == token.CONTINUE {
			n++
		}
		c.jumps[inner].exits[n] = true
		c.line("%s = %d", c.jumps[inner].exit, n)
		c.line("break")
		return
	}
	if tok == token.BREAK {
		c.line("break")
		return
	}
	if post := c.jumps[i].post; post != nil {
		post()
	}
	c.line("continue")
}

func (c *fn) branch(s *ast.BranchStmt) {
	if s.Tok == token.FALLTHROUGH {
		return // the clause writes the next one
	}
	if s.Tok == token.GOTO {
		for i := len(c.jumps) - 1; i >= 0; i-- {
			if j := c.jumps[i]; j.gotoLabel == s.Label.Name {
				tok := token.BREAK
				if j.isLoop {
					tok = token.CONTINUE
				}
				c.jumpTo(i, tok)
				return
			}
		}
		c.t.problem(s.Pos(), "goto in %s", c.top.name)
		c.line("rt.panic(rt.Str {})")
		return
	}
	for i := len(c.jumps) - 1; i >= 0; i-- {
		j := c.jumps[i]
		if s.Label != nil && j.label != s.Label.Name || s.Tok == token.CONTINUE && !j.isLoop {
			continue
		}
		if s.Label == nil && !isBreakable(j.stmt) {
			continue
		}
		if !j.isBlood {
			panic(fmt.Sprintf("%s: break of a switch without a loop", c.where(s)))
		}
		c.jumpTo(i, s.Tok)
		return
	}
	if c.yields != nil {
		c.yieldBranch(s)
		return
	}
	panic(fmt.Sprintf("%s: no target", c.where(s)))
}

func isBreakable(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return true
	}
	return false
}

// hasBreak says if something inside of s breaks out of s itself.
func (c *fn) hasBreak(s ast.Stmt, label string) bool {
	found := false
	c.eachBranch(s, func(b *ast.BranchStmt, target ast.Stmt) {
		if b.Tok == token.BREAK && (target == s || label != "" && b.Label != nil && b.Label.Name == label) {
			found = true
		}
	})
	return found
}

// jumpsPast says if something inside of s breaks or continues a statement around s.
func (c *fn) jumpsPast(s ast.Stmt, label string) bool {
	found := false
	c.eachBranch(s, func(b *ast.BranchStmt, target ast.Stmt) {
		if target == nil && b.Tok != token.FALLTHROUGH && (b.Label == nil || b.Label.Name != label) {
			found = true
		}
	})
	return found
}

// eachBranch calls f for each branch statement in s with its target, or nil if that is outside of s.
func (c *fn) eachBranch(s ast.Stmt, f func(b *ast.BranchStmt, target ast.Stmt)) {
	type scope struct {
		stmt  ast.Stmt
		label string
	}
	var walk func(n ast.Node, scopes []scope)
	walk = func(n ast.Node, scopes []scope) {
		ast.Inspect(n, func(x ast.Node) bool {
			if x == n && len(scopes) > 0 && scopes[len(scopes)-1].stmt == x {
				return true
			}
			switch x := x.(type) {
			case *ast.FuncLit:
				return false
			case *ast.LabeledStmt:
				walk(x.Stmt, append(slices.Clip(scopes), scope{x.Stmt, x.Label.Name}))
				return false
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				if x != n {
					walk(x, append(slices.Clip(scopes), scope{x.(ast.Stmt), ""}))
					return false
				}
			case *ast.BranchStmt:
				for i := len(scopes) - 1; i >= 0; i-- {
					sc := scopes[i]
					if x.Label != nil && sc.label != x.Label.Name || x.Label == nil && !isBreakable(sc.stmt) {
						continue
					}
					_, isFor := sc.stmt.(*ast.ForStmt)
					_, isRange := sc.stmt.(*ast.RangeStmt)
					if x.Tok == token.CONTINUE && !isFor && !isRange {
						continue
					}
					f(x, sc.stmt)
					return true
				}
				f(x, nil)
			}
			return true
		})
	}
	walk(s, []scope{{s, ""}})
}

// early is a value that a deferred call computes when the defer statement runs.
type early struct {
	name  string
	typ   types.Type
	value string
}

func (c *fn) deferStmt(s *ast.DeferStmt) {
	if c.addToDeferList(s) {
		return
	}
	call, pre := c.laterCall(s.Call, false)
	if c.depth == 1 && len(c.jumps) == 0 {
		for _, p := range pre {
			c.emit("let %s = %s", p.name, p.value)
		}
		c.emit("defer { %s }", call)
		return
	}
	flag := c.tempName()
	decl := []string{"let " + flag + " = false"}
	for _, p := range pre {
		decl = append(decl, fmt.Sprintf("let %s: %s = %s", p.name, c.t.typ(p.typ), c.t.zero(p.typ)))
		c.emit("%s = %s", p.name, p.value)
	}
	decl = append(decl, fmt.Sprintf("defer { if %s { %s } }", flag, call))
	c.maybeDefers = append(c.maybeDefers, decl...)
	c.emit("%s = true", flag)
}

// laterCall splits a call into the values that are computed now, and the call. With all, the call
// uses no variable of this function.
func (c *fn) laterCall(e *ast.CallExpr, all bool) (string, []early) {
	var pre []early
	keepText := func(text string, typ types.Type) string {
		name := c.tempName()
		pre = append(pre, early{name, typ, text})
		return name
	}
	keep := func(x ast.Expr, typ types.Type) string {
		text := c.to(x, typ, true)
		if c.constOf(x) != nil {
			return text
		}
		return keepText(text, typ)
	}
	if builtinName(c.info(), e.Fun) != "" {
		e = c.wrapBuiltin(e)
	}
	fun := ast.Unparen(e.Fun)
	sig := c.typeOf(fun).Underlying().(*types.Signature)
	args := func() []string {
		var out []string
		n := sig.Params().Len()
		if tuple := c.spreads(e); tuple != nil {
			names, rest := make([]string, tuple.Len()), []string{}
			for i := range names {
				names[i] = c.tempName()
			}
			c.pre = append(c.pre, fmt.Sprintf("let (%s) = %s", strings.Join(names, ", "), c.value(e.Args[0], true)))
			for i, name := range names {
				if sig.Variadic() && i >= n-1 {
					rest = append(rest, c.converted(name, tuple.At(i).Type(), sig.Params().At(n-1).Type().Underlying().(*types.Slice).Elem()))
					continue
				}
				out = append(out, keepText(c.converted(name, tuple.At(i).Type(), sig.Params().At(i).Type()), sig.Params().At(i).Type()))
			}
			if sig.Variadic() {
				slice := sig.Params().At(n - 1).Type()
				out = append(out, keepText(c.sliceOf(slice, rest, e.Lparen), slice))
			}
			return out
		}
		for i, a := range e.Args {
			if sig.Variadic() && !e.Ellipsis.IsValid() && i >= n-1 {
				break
			}
			out = append(out, keep(a, sig.Params().At(i).Type()))
		}
		if sig.Variadic() && !e.Ellipsis.IsValid() {
			slice := sig.Params().At(n - 1).Type()
			var rest []string
			for _, a := range e.Args[n-1:] {
				rest = append(rest, c.slot(a, slice.Underlying().(*types.Slice).Elem()))
			}
			out = append(out, keepText(c.sliceOf(slice, rest, e.Lparen), slice))
		}
		return out
	}
	text := ""
	switch f := fun.(type) {
	case *ast.FuncLit:
		name, env := c.lift(f)
		if env != "0" {
			env = keepText(env, types.Typ[types.Uint32])
		}
		text = name + "(" + strings.Join(append([]string{env}, args()...), ", ") + ")"
	case *ast.SelectorExpr:
		if sel := c.info().Selections[f]; sel != nil && sel.Kind() == types.MethodVal {
			p := c.place(f.X)
			obj, index, _ := types.LookupFieldOrMethod(p.typ, true, sel.Obj().Pkg(), sel.Obj().Name())
			p = c.follow(p, index[:len(index)-1])
			if recv := obj.(*types.Func).Origin().Signature().Recv().Type(); !isPointer(recv) && !types.IsInterface(recv) {
				// The method gets a copy, which is made now.
				if ptr, ok := p.typ.Underlying().(*types.Pointer); ok {
					p = c.deref(c.load(p), ptr.Elem())
				}
				p = place{kind: isValue, text: keepText(c.load(p), p.typ), typ: p.typ}
				text = c.callMethod(p, sel.Obj().Pkg(), f.Sel.Name, c.instance(f.Sel), args, e.Pos())
				break
			}
			byAddress := p.inHeap() && !isPointer(p.typ) && !types.IsInterface(p.typ)
			if types.IsInterface(p.typ) {
				p = place{kind: isValue, text: keepText("gen.not_nil("+c.load(p)+")", p.typ), typ: p.typ}
			} else if all || !c.atHand(f.X, p, byAddress) {
				if byAddress {
					typ := types.NewPointer(p.typ)
					p = c.deref(keepText(c.addressOf(p, e.Pos()), typ), p.typ)
				} else {
					p = place{kind: isValue, text: keepText(c.load(p), p.typ), typ: p.typ}
				}
			}
			text = c.callMethod(p, sel.Obj().Pkg(), f.Sel.Name, c.instance(f.Sel), args, e.Pos())
			break
		}
		if v, ok := c.info().Uses[f.Sel].(*types.Var); ok { // a function in a field or a package variable
			f0 := keep(fun, v.Type())
			text = "gen." + c.t.sigOf(sig).name + "(" + strings.Join(append([]string{f0}, args()...), ", ") + ")"
			break
		}
		text = c.invoke(fun, args)
	default:
		if name, ok := c.staticFunc(fun); ok {
			text = name + "(" + strings.Join(args(), ", ") + ")"
			break
		}
		f0 := keep(fun, c.typeOf(fun))
		text = "gen." + c.t.sigOf(sig).name + "(" + strings.Join(append([]string{f0}, args()...), ", ") + ")"
	}
	if sig.Results().Len() > 0 {
		text = "let _ = " + text
	}
	return text, pre
}

// wrapBuiltin writes a call of a builtin with a function: defer println(x) is
// defer func(a0 int) { println(a0) }(x), and min(f()) is func(a0, a1 int) int { return min(a0, a1) }(f()).
func (c *fn) wrapBuiltin(e *ast.CallExpr) *ast.CallExpr {
	if builtinName(c.info(), e.Fun) == "recover" {
		c.t.problem(e.Pos(), "defer recover()")
	}
	info := c.info()
	inner := &ast.CallExpr{Fun: e.Fun}
	fields := &ast.FieldList{}
	var params []*types.Var
	param := func(typ types.Type) {
		v := types.NewParam(e.Pos(), c.pkg.Types, fmt.Sprintf("a%d", len(params)), types.Default(typ))
		name, use := ast.NewIdent(v.Name()), ast.NewIdent(v.Name())
		info.Defs[name], info.Uses[use] = v, v
		info.Types[use] = types.TypeAndValue{Type: v.Type()}
		params = append(params, v)
		fields.List = append(fields.List, &ast.Field{Names: []*ast.Ident{name}})
		inner.Args = append(inner.Args, use)
	}
	for _, a := range e.Args {
		if tuple := c.spreads(e); tuple != nil {
			for v := range tuple.Variables() {
				param(v.Type())
			}
		} else if c.isNil(a) {
			typ := types.Universe.Lookup("any").Type()                         // for panic
			if m, ok := info.TypeOf(e.Args[0]).Underlying().(*types.Map); ok { // for delete
				typ = m.Key()
			}
			param(typ)
		} else {
			param(info.TypeOf(a))
		}
	}
	info.Types[inner] = info.Types[e]
	var body ast.Stmt = &ast.ExprStmt{X: inner}
	var results *types.Tuple
	if tv := info.Types[e]; tv.IsValue() {
		body = &ast.ReturnStmt{Results: []ast.Expr{inner}}
		results = types.NewTuple(types.NewParam(e.Pos(), nil, "", tv.Type))
	}
	lit := &ast.FuncLit{Type: &ast.FuncType{Func: e.Pos(), Params: fields}, Body: &ast.BlockStmt{List: []ast.Stmt{body}}}
	info.Types[lit] = types.TypeAndValue{Type: types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), results, false)}
	return &ast.CallExpr{Fun: lit, Args: e.Args}
}

// spreads gives the results of g in f(g()) where g has several.
func (c *fn) spreads(e *ast.CallExpr) *types.Tuple {
	if len(e.Args) != 1 {
		return nil
	}
	tuple, _ := c.typeOf(e.Args[0]).(*types.Tuple)
	return tuple
}

// atHand reports whether a deferred call can use the receiver x, or its address, as it is written: it
// is then still the same when the function ends.
func (c *fn) atHand(x ast.Expr, p place, byAddress bool) bool {
	if !byAddress {
		id, ok := ast.Unparen(x).(*ast.Ident)
		return ok && p.kind == inLocal && c.steady(id)
	}
	if !simple(p.text) {
		return false
	}
	for {
		switch e := ast.Unparen(x).(type) {
		case *ast.SelectorExpr:
			if c.info().Selections[e] == nil {
				return true
			}
			x = e.X
		case *ast.Ident:
			return c.steady(e)
		default:
			return false
		}
	}
}

// steady reports whether a variable is one of the function's outer block that never changes, or in memory.
func (c *fn) steady(id *ast.Ident) bool {
	v, ok := c.info().ObjectOf(id).(*types.Var)
	if !ok || v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
		return ok
	}
	return c.depth == 1 && len(c.jumps) == 0 && (!c.vars.assigned[v] || c.lookup(v).boxed)
}

// thunk makes a func() of a call, with the arguments computed now.
func (c *fn) thunk(e *ast.CallExpr) string {
	if lit, ok := ast.Unparen(e.Fun).(*ast.FuncLit); ok && len(e.Args) == 0 && lit.Type.Results == nil {
		return c.litValue(lit)
	}
	call, pre := c.laterCall(e, true)
	c.top.lits++
	name := fmt.Sprintf("%s_go%d", c.top.name, c.top.lits)
	env := newEnv(c.t)
	for _, p := range pre {
		env.add(p.name, p.typ, p.value)
	}
	c.top.lifted = append(c.top.lifted, fmt.Sprintf("\n@overflow(wrap)\npub fn %s(env: u32) needs { rt.Go } {\n%s    %s\n}\n", name, env.loads(), call))
	id := c.t.sigOf(types.NewSignatureType(nil, nil, nil, nil, nil, false)).target(c.ns + "." + name + "(f.env)")
	return fmt.Sprintf("rt.Func { id: %d, env: %s }", id, env.create(""))
}
