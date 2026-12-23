package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

// env is the environment of a function literal: the values it takes from outside.
type env struct {
	t      *Translator
	names  []string
	types  []string
	values []string
	offs   []int64
	size   int64
	handle bool // the only value is a handle, which can be the environment itself
}

func newEnv(t *Translator) *env { return &env{t: t} }

func (v *env) add(name string, typ types.Type, value string) {
	size, align := v.t.sizeof(typ)
	v.addText(name, v.t.typ(typ), value, size, align, v.t.boxing(typ) == boxHandle)
}

func (v *env) addText(name, typ, value string, size, align int64, handle bool) {
	v.size = roundUp(v.size, align)
	v.names = append(v.names, name)
	v.types = append(v.types, typ)
	v.values = append(v.values, value)
	v.offs = append(v.offs, v.size)
	v.size += size
	v.handle = handle && len(v.names) == 1
}

// loads writes the statements at the start of the literal's function that read the values.
func (v *env) loads() string {
	if v.handle {
		return fmt.Sprintf("    let %s = %s { h: env }\n", v.names[0], v.types[0])
	}
	var b strings.Builder
	for i, name := range v.names {
		fmt.Fprintf(&b, "    let %s = rt.load<%s>(%s)\n", name, v.types[i], plus("rt.addr(env)", v.offs[i]))
	}
	return b.String()
}

// create writes the expression that makes the environment: at a handle, or in the heap if room is "".
func (v *env) create(room string) string {
	if len(v.names) == 0 {
		return "0"
	}
	if v.handle {
		return paren(v.values[0]) + ".h"
	}
	var b strings.Builder
	if room == "" {
		room = fmt.Sprintf("rt.alloc(%d)", v.size)
	}
	fmt.Fprintf(&b, "{ let new_env_ = %s", room)
	for i := range v.names {
		fmt.Fprintf(&b, "; rt.store<%s>(%s, %s)", v.types[i], plus("rt.addr(new_env_)", v.offs[i]), v.values[i])
	}
	b.WriteString("; new_env_ }")
	return b.String()
}

// lift writes the function of a literal. It gives the name to call and the environment for it.
func (c *fn) lift(e *ast.FuncLit) (name, environment string) {
	return c.liftBody(e, e.Type, e.Body, c.typeOf(e).Underlying().(*types.Signature), nil)
}

func (c *fn) liftBody(node ast.Node, typ *ast.FuncType, body *ast.BlockStmt, sig *types.Signature, y *yield) (string, string) {
	c.top.lits++
	name := fmt.Sprintf("%s_f%d", c.top.name, c.top.lits)
	in := &fn{
		t: c.t, pkg: c.pkg, ns: c.ns, name: name, subst: c.subst, parent: c, top: c.top,
		sig: sig, locals: map[*types.Var]*local{}, vars: c.vars, hoisted: map[ast.Expr]string{}, depth: 1, yields: y, framed: true,
	}
	params := []string{"env: u32"}
	if y == nil {
		n := 0
		for _, field := range typ.Params.List {
			for _, id := range field.Names {
				params = append(params, in.param(c.info().Defs[id].(*types.Var), fmt.Sprintf("p%d_", n)))
				n++
			}
			if len(field.Names) == 0 {
				params = append(params, fmt.Sprintf("p%d_: %s", n, c.t.typ(c.typeOf(field.Type))))
				n++
			}
		}
		in.funcBody(body, typ)
	} else {
		params = append(params, y.start(in)...)
		in.flush()
		in.stmts(body.List)
		in.writeComments(body.Rbrace)
		in.line("true")
	}
	environment := newEnv(c.t)
	for _, v := range in.captured {
		l := in.locals[v]
		if l.boxed {
			environment.add(l.name, types.NewPointer(l.typ), c.lookup(v).name)
		} else {
			environment.add(l.name, l.typ, c.lookup(v).name)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n// Go: line %d\n", c.t.prog.Fset.Position(node.Pos()).Line)
	typs := append([]types.Type{types.Typ[types.Uint32]}, varTypes(sig.Params())...)
	bodyName, results := in.splitResults(&b, name, params, typs, sig)
	fmt.Fprintf(&b, "@overflow(wrap)\npub fn %s(%s)%s needs { rt.Go } {\n", bodyName, strings.Join(params, ", ")+results, in.resultText())
	b.WriteString(in.openFrame())
	b.WriteString(environment.loads())
	b.WriteString(in.body.String())
	b.WriteString("}\n")
	c.top.lifted = append(c.top.lifted, b.String())
	room := ""
	if len(environment.names) > 0 && !environment.handle && c.staysAt(node.Pos()) {
		room, _ = c.room(environment.size)
	}
	return name, environment.create(room)
}

func (c *fn) funcLit(e *ast.FuncLit) string {
	name, environment := c.lift(e)
	sig := c.typeOf(e).Underlying().(*types.Signature)
	id := c.t.sigOf(sig).target(c.ns + "." + name + "(" + strings.Join(append([]string{"f.env"}, paramNames(sig.Params().Len())...), ", ") + ")")
	return fmt.Sprintf("rt.Func { id: %d, env: %s }", id, environment)
}

func paramNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("a%d", i)
	}
	return names
}

// funcValue writes a declared function as a value.
func (c *fn) funcValue(e ast.Expr) string {
	typ := c.info().TypeOf(e)
	if id, ok := e.(*ast.Ident); ok {
		if i, ok := c.info().Instances[id]; ok { // its type arguments follow from the context
			typ = i.Type
		}
	}
	sig := c.t.prog.apply(c.subst, typ).Underlying().(*types.Signature)
	at := &fn{t: c.t, pkg: c.pkg, ns: "gen", subst: c.subst}
	at.top, at.vars = at, &varUse{}
	name, ok := at.staticFunc(e)
	if !ok {
		panic(c.where(e) + ": not a function")
	}
	id := c.t.sigOf(sig).target(name + "(" + strings.Join(paramNames(sig.Params().Len()), ", ") + ")")
	return fmt.Sprintf("rt.Func { id: %d }", id)
}

// methodValue writes x.M without a call: a function with x as its environment.
func (c *fn) methodValue(e *ast.SelectorExpr) string {
	sel := c.info().Selections[e]
	sig := c.typeOf(e).Underlying().(*types.Signature)
	p := c.place(e.X)
	obj, index, _ := types.LookupFieldOrMethod(p.typ, true, sel.Obj().Pkg(), sel.Obj().Name())
	p = c.follow(p, index[:len(index)-1])
	method := obj.(*types.Func)
	_, wantPtr := types.Unalias(method.Origin().Signature().Recv().Type()).(*types.Pointer)
	if wantPtr && !isPointer(p.typ) {
		p = place{kind: isValue, text: c.addressOf(p, e.Pos()), typ: types.NewPointer(p.typ)}
	} else if !wantPtr && isPointer(p.typ) {
		ptr := p.typ.Underlying().(*types.Pointer)
		p = place{kind: isValue, text: c.load(c.deref(c.load(p), ptr.Elem())), typ: ptr.Elem()}
	}
	at := &fn{t: c.t, pkg: c.pkg, ns: "gen", subst: c.subst}
	at.top, at.vars = at, &varUse{}
	self, environment := "", ""
	if c.t.boxing(p.typ) == boxHandle && isPointer(p.typ) {
		self = c.t.typ(p.typ) + " { h: f.env }"
		environment = paren(c.load(p)) + ".h"
	} else {
		self = fmt.Sprintf("rt.load<%s>(rt.addr(f.env))", c.t.typ(p.typ))
		environment = fmt.Sprintf("rt.Ptr.new<%s>(%s).h", c.t.typ(p.typ), c.load(p))
	}
	call := at.callMethod(place{kind: isValue, text: self, typ: p.typ}, sel.Obj().Pkg(), sel.Obj().Name(), c.instance(e.Sel), func() []string { return paramNames(sig.Params().Len()) }, e.Pos())
	return fmt.Sprintf("rt.Func { id: %d, env: %s }", c.t.sigOf(sig).target(call), environment)
}

// methodExpr writes T.M: a function whose first parameter is the receiver.
func (c *fn) methodExpr(e *ast.SelectorExpr) string {
	sel := c.info().Selections[e]
	sig := c.typeOf(e).Underlying().(*types.Signature)
	at := &fn{t: c.t, pkg: c.pkg, ns: "gen", subst: c.subst}
	at.top, at.vars = at, &varUse{}
	names := paramNames(sig.Params().Len())
	call := at.callMethod(place{kind: isValue, text: "a0", typ: sig.Params().At(0).Type()}, sel.Obj().Pkg(), sel.Obj().Name(), c.instance(e.Sel), func() []string { return names[1:] }, e.Pos())
	return fmt.Sprintf("rt.Func { id: %d }", c.t.sigOf(sig).target(call))
}

// yield is the body of a loop over a function. It becomes a literal that says if the loop goes on.
// Why it stopped is in a heap variable: 0 it did not, 1 return, 2.. a branch out of the loop.
type yield struct {
	stmt     *ast.RangeStmt
	outer    *fn
	label    string
	state    string // an rt.Ptr<i64> in the outer function, passed as a captured variable
	stateVar *types.Var
	result   *types.Var // holds the results of a return
	branches []*ast.BranchStmt
	params   []types.Type
	returns  bool
}

func (c *fn) rangeFunc(s *ast.RangeStmt, label string, sig *types.Signature) {
	c.sequence(s.X)
	seq := c.tempName()
	c.emit("let %s = %s", seq, c.expr(s.X))
	y := &yield{stmt: s, outer: c, label: label}
	yieldSig := sig.Params().At(0).Type().Underlying().(*types.Signature)
	for v := range yieldSig.Params().Variables() {
		y.params = append(y.params, v.Type())
	}
	// The state and the results live in variables that the literal captures.
	newVar := func(typ types.Type) (*types.Var, string) {
		name := c.tempName()
		v := types.NewVar(token.NoPos, nil, name, typ)
		c.locals[v] = &local{name: name, typ: typ, boxed: true, stays: c.staysAt(s.Pos())}
		return v, name
	}
	y.stateVar, y.state = newVar(types.Typ[types.Int])
	c.line("let %s = %s", y.state, c.variable(c.locals[y.stateVar], "0"))
	results := c.resultTypes()
	if results.Len() > 0 {
		var typ types.Type = results
		if results.Len() == 1 {
			typ = results.At(0).Type()
		}
		var name string
		if tuple, ok := typ.(*types.Tuple); ok {
			fields := make([]*types.Var, tuple.Len())
			for i := range fields {
				fields[i] = types.NewField(token.NoPos, nil, fmt.Sprintf("r%d", i), tuple.At(i).Type(), false)
			}
			typ = types.NewStruct(fields, nil)
		}
		y.result, name = newVar(typ)
		c.line("let %s = %s", name, c.variable(c.locals[y.result], c.t.zero(typ)))
	}
	name, environment := c.liftBody(s, nil, s.Body, types.NewSignatureType(nil, nil, nil, yieldSig.Params(), types.NewTuple(types.NewParam(token.NoPos, nil, "", types.Typ[types.Bool])), false), y)
	id := c.t.sigOf(yieldSig).target(c.ns + "." + name + "(" + strings.Join(append([]string{"f.env"}, paramNames(len(y.params))...), ", ") + ")")
	c.emit("gen.%s(%s, rt.Func { id: %d, env: %s })", c.t.sigOf(sig).name, seq, id, environment)
	if y.returns {
		c.line("if %s.get() == 1 {", y.state)
		c.depth++
		if c.yields != nil {
			c.passReturn(y)
		} else if y.result == nil {
			c.line("return")
		} else if c.sig.Results().Len() == 1 {
			c.returnValues([]string{c.load(c.varPlace(y.result))})
		} else {
			r := c.tempName()
			c.line("let %s = %s", r, c.load(c.varPlace(y.result)))
			var parts []string
			for i := range c.sig.Results().Len() {
				parts = append(parts, fmt.Sprintf("%s.r%d", r, i))
			}
			c.returnValues(parts)
		}
		c.depth--
		c.line("}")
	}
	for i, b := range y.branches {
		c.line("if %s.get() == %d {", y.state, i+2)
		c.depth++
		c.branch(b)
		c.depth--
		c.line("}")
	}
}

// start declares the loop's variables as parameters of the literal.
func (y *yield) start(in *fn) []string {
	var params []string
	for i, typ := range y.params {
		name := fmt.Sprintf("p%d_", i)
		params = append(params, name+": "+in.t.typ(typ))
		// Go's compiler stores one after the other, although the language wants both at once.
		in.storeAll([]ast.Expr{[]ast.Expr{y.stmt.Key, y.stmt.Value}[i]}, []string{name}, []types.Type{typ})
	}
	return params
}

// yieldBranch leaves the literal for a break or continue that no loop inside of it takes.
func (c *fn) yieldBranch(s *ast.BranchStmt) {
	y := c.yields
	own := s.Label == nil || s.Label.Name == y.label
	if own && s.Tok == token.CONTINUE {
		c.line("return true")
		return
	}
	if !own {
		y.branches = append(y.branches, s)
		c.line("%s", c.store(c.varPlace(y.stateVar), fmt.Sprint(len(y.branches)+1)))
	}
	c.line("return false")
}

func (c *fn) yieldReturn(s *ast.ReturnStmt) {
	y := c.yields
	y.returns = true
	res := y.outer.resultTypes()
	if y.result != nil && len(s.Results) > 0 {
		p := c.varPlace(y.result)
		if res.Len() == 1 {
			c.emit("%s", c.store(p, c.to(s.Results[0], res.At(0).Type(), true)))
		} else if len(s.Results) == 1 {
			text, from := c.pair(s.Results[0])
			names := make([]string, len(from))
			for i := range names {
				names[i] = c.tempName()
			}
			c.emit("let (%s) = %s", strings.Join(names, ", "), text)
			for i := range names {
				c.emit("%s", c.store(c.field(p, i), c.converted(names[i], from[i], res.At(i).Type())))
			}
		} else {
			for i, r := range s.Results {
				c.emit("%s", c.store(c.field(p, i), c.to(r, res.At(i).Type(), true)))
			}
		}
	} else if y.result != nil {
		c.t.problem(s.Pos(), "return of named results in a loop over a function")
	}
	c.emit("%s", c.store(c.varPlace(y.stateVar), "1"))
	c.line("return false")
}

func (c *fn) resultTypes() *types.Tuple {
	for c.yields != nil {
		c = c.yields.outer
	}
	return c.sig.Results()
}

// passReturn hands a return on to the loop around this one.
func (c *fn) passReturn(inner *yield) {
	y := c.yields
	y.returns = true
	if inner.result != nil {
		c.line("%s", c.store(c.varPlace(y.result), c.load(c.varPlace(inner.result))))
	}
	c.line("%s", c.store(c.varPlace(y.stateVar), "1"))
	c.line("return false")
}
