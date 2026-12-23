package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"strings"
)

// recover. Blood can't unwind the stack: see rt/recover.blood. A function with a deferred call that recovers runs
// its body in a goroutine of its own and waits for it.

// catches says if a deferred call of a function recovers.
func (c *fn) catches(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			found = found || c.t.reach.recovers(c.info(), n.Call.Fun)
		}
		return !found
	})
	return found
}

// recovers says if a function, literal or method calls recover itself.
func (r *Reach) recovers(info *types.Info, fun ast.Expr) bool {
	switch f := ast.Unparen(fun).(type) {
	case *ast.FuncLit:
		return recovers(info, f.Body)
	case *ast.Ident:
		fn, _ := info.Uses[f].(*types.Func)
		return fn != nil && r.funcRecovers(fn)
	case *ast.SelectorExpr:
		return r.recovers(info, f.Sel)
	case *ast.IndexExpr:
		return r.recovers(info, f.X)
	case *ast.IndexListExpr:
		return r.recovers(info, f.X)
	}
	return false
}

func (r *Reach) funcRecovers(fn *types.Func) bool {
	decl := r.decls[fn.Origin()]
	return decl != nil && decl.Body != nil && recovers(r.prog.Packages[fn.Pkg().Path()].Info, decl.Body)
}

// noRecover reports what is not translated: a call of a function value cannot tell whether the function recovers.
func (c *fn) noRecover(fun ast.Expr) {
	if c.t.reach.recovers(c.info(), fun) {
		c.t.problem(fun.Pos(), "a function that recovers is used as a value")
	}
}

// noRecoverBehind reports a deferred call of an interface method that recovers in one of its types.
func (c *fn) noRecoverBehind(call *ast.CallExpr) {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	m, ok := c.info().Uses[sel.Sel].(*types.Func)
	if !ok || m.Signature().Recv() == nil || !types.IsInterface(m.Signature().Recv().Type()) {
		return
	}
	for _, f := range c.t.reach.FuncOrder {
		if f.Recv != nil && f.Obj.Name() == m.Name() && c.t.reach.funcRecovers(f.Obj) {
			c.t.problem(call.Pos(), "defer of a method of an interface, and %s recovers", f.Key)
		}
	}
}

// recovers says if a body calls recover itself.
func recovers(info *types.Info, body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			found = found || builtinName(info, n.Fun) == "recover"
		}
		return !found
	})
	return found
}

// nameResults gives names to results without one that are in the heap.
func (c *fn) nameResults(stays bool) {
	for v := range c.sig.Results().Variables() {
		v = types.NewVar(v.Pos(), v.Pkg(), "", v.Type())
		c.locals[v] = &local{name: c.tempName() + "_res", typ: v.Type(), boxed: true, stays: stays}
		c.results = append(c.results, v)
	}
}

// catchCall writes the goroutine that runs the body of a function, and the statements that start it and
// wait for it. params and args are what the body gets.
func (c *fn) catchCall(out *strings.Builder, inner string, params, args []string, typs []types.Type) string {
	run := c.name + "_run"
	env := newEnv(c.t)
	env.add("catch_", types.Typ[types.Uint32], "catch_")
	env.add("unused_", types.Typ[types.Uint32], "0u32") // so that the environment is never the value itself
	for i, arg := range args {
		if params[i] == "env" { // the environment of a literal
			params[i] = "outer_"
		}
		env.add(params[i], typs[i], arg)
	}
	fmt.Fprintf(out, "@overflow(wrap)\npub fn %s(env: u32) needs { rt.Go } {\n%s    rt.catch_begin(catch_)\n    %s(%s)\n    rt.catch_end()\n}\n\n",
		run, strings.ReplaceAll(env.loads(), "    let unused_ = rt.load<u32>(rt.addr(env) + 4)\n", ""), inner, strings.Join(params, ", "))
	id := c.t.sigOf(types.NewSignatureType(nil, nil, nil, nil, nil, false)).target(c.ns + "." + run + "(f.env)")
	return fmt.Sprintf("let catch_ = rt.catch_new()\n    rt.go(rt.Func { id: %d, env: %s })\n    rt.catch_wait(catch_)", id, env.create(""))
}

// panicError is the type of the runtime's own errors, from the overlay of package runtime.
func (p *Program) panicError() types.Type { return p.runtimeType("panicError") }

func (p *Program) runtimeType(name string) types.Type {
	return p.Packages["runtime"].Types.Scope().Lookup(name).Type()
}

// mayBeNil says if panic(v) for a v of this type can be panic(nil).
func mayBeNil(typ types.Type) bool {
	return types.IsInterface(typ) || types.Identical(typ, types.Typ[types.UntypedNil])
}

// nilError is the type of what panic(nil) panics with.
func (p *Program) nilError() types.Type { return types.NewPointer(p.runtimeType("PanicNilError")) }

// recovered writes gen.recovered, which is Go's recover. The runtime only has the text of its own
// panics.
func (t *Translator) recovered() string {
	if !t.usesRecover {
		t.usesRecover = true
		fmt.Fprintf(&t.file("gen", "recover").body, `
/// recover(): panic is what the function that calls it can recover.
pub fn recovered(panic: u32) -> rt.Iface needs { rt.Go } {
    let (panicking, v, text) = rt.recover_from(panic)
    if panicking && v.t == 0 {
        return rt.Iface { t: if rt.is_own_error(text) { %d } else { %d }, k: 1, d: text.v }
    }
    v
}
`, t.typeID(t.prog.panicError()), t.typeID(types.Typ[types.String]))
	}
	return "gen.recovered(direct_)"
}
