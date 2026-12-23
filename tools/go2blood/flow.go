package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"math/big"
	"strconv"
	"strings"
)

// keepNames makes sure that no variable inside of a loop hides one that the loop uses after its body.
func (c *fn) keepNames(vars []*types.Var, uses ...ast.Node) (done func()) {
	before := len(c.busy)
	for _, v := range vars {
		c.busy = append(c.busy, c.lookup(v).name)
	}
	for _, n := range uses {
		if n == nil || n == ast.Expr(nil) || n == ast.Stmt(nil) {
			continue
		}
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				v, _ := c.info().Uses[id].(*types.Var)
				for f := c; f != nil; f = f.parent { // a variable of a literal in there is not declared yet
					if l := f.locals[v]; l != nil {
						c.busy = append(c.busy, l.name)
						break
					}
				}
			}
			return true
		})
	}
	return func() { c.busy = c.busy[:before] }
}

func (c *fn) forStmt(s *ast.ForStmt, label string) {
	if s.Init != nil {
		c.line("{")
		c.depth++
		c.stmt(s.Init, "")
		defer func() { c.depth--; c.line("}") }()
	}
	// A literal that keeps the loop's variable keeps the one of its own turn.
	var fresh []*types.Var
	if init, ok := s.Init.(*ast.AssignStmt); ok && init.Tok == token.DEFINE {
		for _, l := range init.Lhs {
			if v := c.isNew(l); v != nil && c.locals[v].boxed {
				fresh = append(fresh, v)
			}
		}
	}
	j := &jump{stmt: s, label: label, isLoop: true, isBlood: true}
	if s.Post != nil || len(fresh) > 0 {
		j.post = func() {
			for _, v := range fresh {
				l := c.locals[v]
				c.line("%s = %s", l.name, c.variable(l, c.load(c.deref(l.name, l.typ))))
			}
			if s.Post != nil {
				c.stmt(s.Post, "")
			}
		}
	}
	c.enter(j)
	defer c.keepNames(fresh, s.Cond, s.Post)()
	if s.Cond == nil {
		c.line("while true {") // a loop that nothing leaves is an error in Blood
	} else {
		cond := c.nested(func() string { c.sequence(s.Cond); return c.cond(s.Cond) })
		if hasBareBrace(cond) {
			cond = "(" + cond + ")"
		}
		c.line("while %s {", cond)
	}
	c.block(s.Body.List, s.Body.Rbrace)
	if j.post != nil && !jumps(s.Body.List) {
		c.depth++
		j.post()
		c.depth--
	}
	c.line("}")
	c.leave(j)
}

// jumps says if a list of statements never reaches its end.
func jumps(list []ast.Stmt) bool {
	if len(list) == 0 {
		return false
	}
	switch s := list[len(list)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok != token.FALLTHROUGH
	case *ast.BlockStmt:
		return jumps(s.List)
	}
	return false
}

func (c *fn) rangeStmt(s *ast.RangeStmt, label string) {
	typ := c.typeOf(s.X)
	if sig, ok := typ.Underlying().(*types.Signature); ok {
		c.line("{")
		c.depth++
		c.rangeFunc(s, label, sig)
		c.depth--
		c.line("}")
		return
	}
	c.line("{")
	c.depth++
	defer func() { c.depth--; c.line("}") }()
	defer c.keepNames(nil)()
	c.sequence(s.X)
	if ptr, ok := typ.Underlying().(*types.Pointer); ok {
		typ = ptr.Elem()
	}
	key, value := s.Key, s.Value
	if key != nil && isBlankIdent(key) {
		key = nil
	}
	if value != nil && isBlankIdent(value) {
		value = nil
	}
	j := &jump{stmt: s, label: label, isLoop: true, isBlood: true}
	bind := func(k string, keyType types.Type, v string, valueType types.Type) {
		if s.Tok == token.ASSIGN {
			var places []ast.Expr
			for _, l := range []ast.Expr{key, value} {
				if l != nil {
					places = append(places, l)
				}
			}
			c.sequenceStore(places, nil)
			// The value is read before anything is stored.
			if _, isName := key.(*ast.Ident); key != nil && value != nil && (!isName || c.place(key).kind != inLocal) {
				v = c.once(v)
			}
		}
		c.storeAll([]ast.Expr{key, value}, []string{k, v}, []types.Type{keyType, valueType})
	}
	body := func(head string, start func()) {
		c.enter(j)
		c.line("%s", head)
		c.depth++
		start()
		c.stmts(s.Body.List)
		c.writeComments(s.Body.Rbrace)
		if j.post != nil && !jumps(s.Body.List) {
			j.post()
		}
		c.depth--
		c.line("}")
		c.leave(j)
	}
	// The loop's own variable can count if the body does not change it.
	counter := func(typ types.Type, first string) string {
		if key != nil {
			if v := c.isNew(key); v != nil && !c.vars.assigned[v] && !c.vars.pointed[v] {
				l := c.declare(v)
				key = nil
				c.busy = append(c.busy, l.name)
				c.emit("let %s: %s = %s", l.name, c.t.typ(typ), first)
				return l.name
			}
		}
		name := c.tempName()
		c.emit("let %s: %s = %s", name, c.t.typ(typ), first)
		return name
	}
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			text := c.once(c.expr(s.X))
			i := counter(types.Typ[types.Int], "0")
			width := c.tempName()
			j.post = func() { c.line("%s += %s", i, width) }
			r := c.tempName()
			if value == nil {
				r = "_"
			}
			body(fmt.Sprintf("while %s < %s.len() {", i, text), func() {
				c.line("let (%s, %s) = %s.rune_at(%s)", r, width, text, i)
				bind(i, types.Typ[types.Int], r, types.Typ[types.Rune])
			})
			return
		}
		if key != nil {
			if v := c.isNew(key); v != nil {
				typ = c.t.prog.apply(c.subst, v.Type())
			}
		}
		n := c.to(s.X, types.Default(typ), true)
		if c.constOf(s.X) == nil {
			n = c.once(n)
		}
		i := counter(types.Default(typ), "0")
		j.post = func() { c.line("%s += 1", i) }
		body(fmt.Sprintf("while %s < %s {", i, n), func() { bind(i, types.Default(typ), "", nil) })
	case *types.Slice:
		list := c.once(c.expr(s.X))
		if c.t.prog.backward[s] {
			i := counter(types.Typ[types.Int], list+".len()")
			body(fmt.Sprintf("while %s > 0 {", i), func() {
				c.line("%s -= 1", i)
				bind(i, types.Typ[types.Int], list+".at("+i+")", u.Elem())
			})
			return
		}
		i := counter(types.Typ[types.Int], "0")
		j.post = func() { c.line("%s += 1", i) }
		body(fmt.Sprintf("while %s < %s.len() {", i, list), func() {
			bind(i, types.Typ[types.Int], list+".at("+i+")", u.Elem())
		})
	case *types.Array:
		var p place
		if value == nil {
			if c.calls(s.X) { // else only the length counts, which the type says
				c.emit("let _ = %s", c.expr(s.X))
			}
		} else if isPointer(c.typeOf(s.X)) {
			p = c.deref(c.once(c.expr(s.X)), typ)
		} else {
			p = place{kind: inLocal, text: c.once(c.expr(s.X)), typ: typ}
		}
		i := counter(types.Typ[types.Int], "0")
		j.post = func() { c.line("%s += 1", i) }
		body(fmt.Sprintf("while %s < %d {", i, u.Len()), func() {
			elem := ""
			if value != nil && p.kind == inLocal {
				elem = p.text + "[" + i + ".to_u64()]"
			} else if value != nil {
				size, _ := c.t.sizeof(u.Elem())
				elem = c.load(place{kind: inMemory, text: fmt.Sprintf("%s + %s.to_u64() * %d", c.address(p), i, size), typ: u.Elem(), off: p.offset()})
			}
			bind(i, types.Typ[types.Int], elem, u.Elem())
		})
	case *types.Map:
		m := c.once(c.expr(s.X))
		i := c.tempName()
		c.line("let %s = %s.first()", i, m)
		j.post = func() { c.line("%s = %s.next(%s)", i, m, i) }
		body(fmt.Sprintf("while %s >= 0 {", i), func() {
			bind(m+".key_at("+i+")", u.Key(), m+".value_at("+i+")", u.Elem())
		})
	case *types.Chan:
		ch := c.once(c.expr(s.X))
		body("loop {", func() {
			v, ok := c.tempName(), c.tempName()
			c.line("let (%s, %s) = %s.receive2()", v, ok, ch)
			c.line("if !%s { break }", ok)
			bind(v, u.Elem(), "", nil)
		})
	default:
		panic(c.where(s) + ": range over " + typ.String())
	}
}

// once gives a name to a value that is used many times.
func (c *fn) once(text string) string {
	name := c.tempName()
	c.emit("let %s = %s", name, text)
	return name
}

// clauseBody gives the statements of a case, with those of the next ones if it falls through.
func clauseBody(clauses []ast.Stmt, i int) []ast.Stmt {
	body := clauses[i].(*ast.CaseClause).Body
	if n := len(body); n > 0 {
		if b, ok := body[n-1].(*ast.BranchStmt); ok && b.Tok == token.FALLTHROUGH {
			own := &ast.BlockStmt{Lbrace: clauses[i].(*ast.CaseClause).Colon, List: body[:n-1], Rbrace: b.Pos()}
			for _, s := range own.List {
				a, isAssign := s.(*ast.AssignStmt)
				if _, isDecl := s.(*ast.DeclStmt); isDecl || isAssign && a.Tok == token.DEFINE { // not for the next case
					return append([]ast.Stmt{own}, clauseBody(clauses, i+1)...)
				}
			}
			return append(append([]ast.Stmt{}, own.List...), clauseBody(clauses, i+1)...)
		}
	}
	return body
}

func (c *fn) clauseEnd(clauses []ast.Stmt, i int) token.Pos {
	return clauses[i].End()
}

func (c *fn) switchStmt(s *ast.SwitchStmt, label string) {
	if s.Init != nil {
		c.line("{")
		c.depth++
		c.stmt(s.Init, "")
		defer func() { c.depth--; c.line("}") }()
	}
	clauses := s.Body.List
	if len(clauses) == 0 {
		if s.Tag != nil {
			c.sequence(s.Tag)
			c.emit("let _ = %s", c.expr(s.Tag))
		}
		return
	}
	if s.Tag == nil {
		c.breakable(s, label, func() { c.ifChain(clauses, func(e ast.Expr) string { return c.expr(e) }) })
		return
	}
	typ := c.typeOf(s.Tag)
	c.sequence(s.Tag)
	basic, _ := typ.Underlying().(*types.Basic)
	constant := true
	for _, cl := range clauses {
		for _, e := range cl.(*ast.CaseClause).List {
			constant = constant && c.constOf(e) != nil
		}
	}
	if constant && basic != nil && basic.Info()&types.IsInteger != 0 && c.constOf(s.Tag) == nil {
		tag := c.cond(s.Tag)
		c.flush()
		c.breakable(s, label, func() { c.matchInts(clauses, tag, typ) })
		return
	}
	if constant {
		c.view(s.Tag)
	}
	tag := c.once(c.to(s.Tag, types.Default(typ), true))
	c.breakable(s, label, func() {
		c.ifChain(clauses, func(e ast.Expr) string {
			other := c.typeOf(e)
			if c.isNil(e) {
				return tag + ".is_nil()"
			}
			t := types.Default(typ)
			x := tag
			if types.IsInterface(other) && !types.IsInterface(t) {
				x = c.t.toIface(t, tag)
				t = other
			}
			return c.compare(x, c.to(e, t, false), t, false)
		})
	})
}

func (c *fn) matchInts(clauses []ast.Stmt, tag string, typ types.Type) {
	c.line("match %s {", tag)
	c.depth++
	def := -1
	for i, cl := range clauses {
		clause := cl.(*ast.CaseClause)
		if clause.List == nil {
			def = i
			continue
		}
		c.writeComments(clause.Case)
		var pats []string
		for _, e := range clause.List {
			if ref, ok := c.constRef(e, typ); ok {
				pats = append(pats, ref)
			} else {
				pats = append(pats, c.constText(c.constOf(e), typ, false))
			}
		}
		c.line("%s => {", strings.Join(pats, " | "))
		c.block(clauseBody(clauses, i), c.clauseEnd(clauses, i))
		c.line("}")
	}
	if def < 0 {
		c.line("_ => {}")
	} else {
		c.line("_ => {")
		c.block(clauseBody(clauses, def), c.clauseEnd(clauses, def))
		c.line("}")
	}
	c.depth--
	c.line("}")
}

// longChain is the number of cases from which a switch is no longer one chain of if and else:
// each else is one level deeper for Blood, and it refuses code that nests too deep.
const longChain = 100

// ifChain writes the cases of a switch as if and else.
func (c *fn) ifChain(clauses []ast.Stmt, test func(ast.Expr) string) {
	def := -1
	var cases []int
	for i, cl := range clauses {
		if cl.(*ast.CaseClause).List == nil {
			def = i
		} else {
			cases = append(cases, i)
		}
	}
	body := func(i int) { c.block(clauseBody(clauses, i), c.clauseEnd(clauses, i)) }
	other := func() { body(def) }
	if def < 0 {
		other = nil
	}
	if len(cases) <= longChain {
		c.chain(clauses, cases, test, body, other)
		return
	}
	// First find the number of the case, in chains that are short enough, then do what it says.
	found := c.tempName()
	c.emit("let %s: i64 = -1", found)
	for k := 0; k < len(cases); k += longChain {
		c.line("if %s < 0 {", found)
		c.depth++
		c.chain(clauses, cases[k:min(k+longChain, len(cases))], test, func(i int) { c.line("%s = %d", found, i) }, nil)
		c.depth--
		c.line("}")
	}
	c.line("match %s {", found)
	c.depth++
	for _, i := range cases {
		c.line("%d => {", i)
		body(i)
		c.line("}")
	}
	c.line("_ => {")
	if other != nil {
		other()
	}
	c.line("}")
	c.depth--
	c.line("}")
}

// chain writes one chain of if and else for the given cases; other is what the default does.
func (c *fn) chain(clauses []ast.Stmt, cases []int, test func(ast.Expr) string, body func(int), other func()) {
	opened, nesting := false, 0
	for _, i := range cases {
		clause := clauses[i].(*ast.CaseClause)
		var tests []string
		for k, e := range clause.List {
			if k == 0 {
				c.sequence(e)
				tests = append(tests, c.logicText(test(e), len(clause.List)))
			} else {
				tests = append(tests, c.logicText(c.nested(func() string { c.sequence(e); return test(e) }), len(clause.List)))
			}
		}
		cond := strings.Join(tests, " || ")
		if hasBareBrace(cond) {
			cond = "(" + cond + ")"
		}
		if opened && len(c.pre) > 0 {
			c.line("} else {")
			c.depth++
			nesting++
			opened = false
		}
		if opened {
			c.line("} else if %s {", cond)
		} else {
			c.emit("if %s {", cond)
			opened = true
		}
		body(i)
	}
	if other != nil {
		if opened {
			c.line("} else {")
		} else {
			c.line("{")
		}
		other()
		opened = true
	}
	if opened {
		c.line("}")
	}
	for range nesting {
		c.depth--
		c.line("}")
	}
}

func (c *fn) logicText(text string, n int) string {
	if n > 1 && (strings.Contains(text, "&&") || strings.HasPrefix(text, "{")) {
		return "(" + text + ")"
	}
	return text
}

func (c *fn) typeSwitch(s *ast.TypeSwitchStmt, label string) {
	if s.Init != nil {
		c.line("{")
		c.depth++
		c.stmt(s.Init, "")
		defer func() { c.depth--; c.line("}") }()
	}
	var x ast.Expr
	switch a := s.Assign.(type) {
	case *ast.AssignStmt:
		x = a.Rhs[0].(*ast.TypeAssertExpr).X
	case *ast.ExprStmt:
		x = a.X.(*ast.TypeAssertExpr).X
	}
	c.sequence(x)
	c.line("{")
	c.depth++
	defer func() { c.depth--; c.line("}") }()
	v := c.once(c.expr(x))
	clauses := s.Body.List
	concrete := true
	for _, cl := range clauses {
		for _, e := range cl.(*ast.CaseClause).List {
			if !c.isNil(e) && types.IsInterface(c.typeOf(e)) {
				concrete = false
			}
		}
	}
	body := func(i int) {
		clause := clauses[i].(*ast.CaseClause)
		c.depth++
		if obj, ok := c.info().Implicits[clause].(*types.Var); ok && usesVar(c.info(), clause.Body, obj) {
			value := v
			if len(clause.List) == 1 && !c.isNil(clause.List[0]) {
				value = c.assertValue(v, c.typeOf(clause.List[0]))
			}
			c.let(obj, value, false)
		}
		c.depth--
		c.block(clause.Body, c.clauseEnd(clauses, i))
	}
	c.breakable(s, label, func() {
		if !concrete {
			c.typeChain(clauses, v, body)
			return
		}
		c.line("match %s.t {", v)
		c.depth++
		def := -1
		seen := map[int]bool{}
		for i, cl := range clauses {
			clause := cl.(*ast.CaseClause)
			if clause.List == nil {
				def = i
				continue
			}
			c.writeComments(clause.Case)
			var pats []string
			for _, e := range clause.List {
				id := 0
				if !c.isNil(e) {
					id = c.t.typeID(c.typeOf(e))
				}
				if !seen[id] { // the types of a generic function can turn out the same
					seen[id] = true
					pats = append(pats, strconv.Itoa(id))
				}
			}
			if len(pats) == 0 {
				continue
			}
			c.line("%s => {", strings.Join(pats, " | "))
			body(i)
			c.line("}")
		}
		if def < 0 {
			c.line("_ => {}")
		} else {
			c.line("_ => {")
			body(def)
			c.line("}")
		}
		c.depth--
		c.line("}")
	})
}

func (c *fn) typeChain(clauses []ast.Stmt, v string, body func(int)) {
	def := -1
	head := "if"
	for i, cl := range clauses {
		clause := cl.(*ast.CaseClause)
		if clause.List == nil {
			def = i
			continue
		}
		var tests []string
		for _, e := range clause.List {
			if c.isNil(e) {
				tests = append(tests, v+".is_nil()")
			} else {
				tests = append(tests, c.typeTest(v, c.typeOf(e)))
			}
		}
		c.line("%s %s {", head, strings.Join(tests, " || "))
		body(i)
		head = "} else if"
	}
	if def >= 0 {
		if head == "if" {
			c.line("{")
		} else {
			c.line("} else {")
		}
		body(def)
	}
	c.line("}")
}

func usesVar(info *types.Info, body []ast.Stmt, v *types.Var) bool {
	found := false
	for _, s := range body {
		ast.Inspect(s, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && info.Uses[id] == v {
				found = true
			}
			return !found
		})
	}
	return found
}

// selectStmt writes a select. Each case tries its channel, in another order each time, so that all of them get
// their turn. If none is ready and there is no default, the thread waits for any channel
// to change.
func (c *fn) selectStmt(s *ast.SelectStmt, label string) {
	type ready struct {
		clause *ast.CommClause
		ch     string
		value  string
	}
	var cases []ready
	var def *ast.CommClause
	c.line("{")
	c.depth++
	defer func() { c.depth--; c.line("}") }()
	for _, x := range s.Body.List {
		clause := x.(*ast.CommClause)
		if clause.Comm == nil {
			def = clause
			continue
		}
		r := ready{clause: clause}
		switch comm := clause.Comm.(type) {
		case *ast.SendStmt:
			elem := c.typeOf(comm.Chan).Underlying().(*types.Chan).Elem()
			c.sequence(comm.Chan)
			r.ch = c.once(c.expr(comm.Chan))
			c.sequenceTo([]types.Type{elem}, comm.Value)
			r.value = c.once(c.to(comm.Value, elem, true))
		default:
			ch := commChan(comm)
			c.sequence(ch)
			r.ch = c.once(c.expr(ch))
		}
		cases = append(cases, r)
	}
	if len(cases) == 0 && def == nil { // select {} never ends
		c.line("while true { rt.chan_wait(rt.chan_ticket()) }")
		return
	}
	which := c.tempName()
	c.line("let %s: i64 = -1", which)
	received := make([]string, len(cases))
	for i, r := range cases {
		if r.value == "" {
			received[i] = c.tempName()
			elem := c.typeOf(commChan(r.clause.Comm)).Underlying().(*types.Chan).Elem()
			c.line("let %s: (%s, bool) = (%s, false)", received[i], c.t.typ(elem), c.t.zero(elem))
		}
	}
	try := func(i int) string {
		if r := cases[i]; r.value != "" {
			return fmt.Sprintf("if %s.try_send(%s) { %s = %d }", r.ch, r.value, which, i)
		}
		return fmt.Sprintf("let (ready_, value_, ok_) = %s.try_receive(); if ready_ { %s = (value_, ok_); %s = %d }", cases[i].ch, received[i], which, i)
	}
	turn, step := c.tempName(), c.tempName()
	prime := len(cases)
	for !big.NewInt(int64(prime)).ProbablyPrime(0) {
		prime++
	}
	if len(cases) > 1 {
		c.line("let (%s, %s) = rt.select_order(%d)", turn, step, prime)
	}
	c.line("loop {")
	c.depth++
	c.line("let seen_ = rt.chan_ticket()")
	switch len(cases) {
	case 0:
	case 1:
		c.line("%s", try(0))
	default: // a full round ends where it began
		c.line("for _ in 0..%d {", prime)
		c.line("    match %s {", turn)
		for i := range cases {
			c.line("        %d => { %s }", i, try(i))
		}
		c.line("        _ => {}")
		c.line("    }")
		c.line("    if %s >= 0 { break }", which)
		c.line("    %s = (%s + %s) %% %d", turn, turn, step, prime)
		c.line("}")
	}
	c.line("if %s >= 0 { break }", which)
	if def != nil {
		c.line("break")
	} else {
		c.line("rt.chan_wait(seen_)")
	}
	c.depth--
	c.line("}")
	c.breakable(s, label, func() {
		c.line("match %s {", which)
		c.depth++
		for i, r := range cases {
			c.line("%d => {", i)
			c.depth++
			if a, ok := r.clause.Comm.(*ast.AssignStmt); ok {
				v, okName := c.tempName(), c.tempName()
				c.line("let (%s, %s) = %s", v, okName, received[i])
				elem := c.typeOf(commChan(a)).Underlying().(*types.Chan).Elem()
				c.storeStmt(a.Lhs, []string{v, okName}[:len(a.Lhs)], []types.Type{elem, types.Typ[types.Bool]})
			}
			c.stmts(r.clause.Body)
			c.depth--
			c.line("}")
		}
		c.line("_ => {")
		if def != nil {
			c.block(def.Body, def.End())
		}
		c.line("}")
		c.depth--
		c.line("}")
	})
}

func commChan(s ast.Stmt) ast.Expr {
	switch comm := s.(type) {
	case *ast.ExprStmt:
		return ast.Unparen(comm.X).(*ast.UnaryExpr).X
	case *ast.AssignStmt:
		return ast.Unparen(comm.Rhs[0]).(*ast.UnaryExpr).X
	}
	return s.(*ast.SendStmt).Chan
}
