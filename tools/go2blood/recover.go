package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"strings"
)

// recover. Blood can't unwind the stack. So a function with a deferred call that recovers runs its body
// in a goroutine of its own and waits for it (rt/recover.blood). A panic runs the deferred calls on top
// of the stack where it happens. Then that goroutine stops for good, and the waiting function returns.
// The deferred calls of the functions in between do not run: a mutex that they hold stays locked.

// catches says if a deferred call of a function recovers.
func (c *fn) catches(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			switch f := ast.Unparen(n.Call.Fun).(type) {
			case *ast.FuncLit:
				found = found || recovers(c.info(), f.Body)
			case *ast.Ident:
				found = found || c.calleeRecovers(f)
			case *ast.SelectorExpr:
				found = found || c.calleeRecovers(f.Sel)
			}
		}
		return !found
	})
	return found
}

func (c *fn) calleeRecovers(name *ast.Ident) bool {
	obj, ok := c.info().Uses[name].(*types.Func)
	if !ok || obj.Pkg() == nil {
		return false
	}
	decl, pkg := c.t.reach.decls[obj.Origin()], c.t.prog.Packages[obj.Pkg().Path()]
	return decl != nil && decl.Body != nil && recovers(pkg.Info, decl.Body)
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

// nameResults gives names to results without one: the body writes them to the heap.
func (c *fn) nameResults() {
	for v := range c.sig.Results().Variables() {
		v = types.NewVar(v.Pos(), v.Pkg(), "", v.Type())
		c.locals[v] = &local{name: c.tempName() + "_res", typ: v.Type(), boxed: true}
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

// panicError is the type of the runtime's own errors, from the overlay of package runtime. It is nil
// in a program without that package.
func (p *Program) panicError() types.Type {
	if runtime := p.Packages["runtime"]; runtime != nil {
		if name := runtime.Types.Scope().Lookup("panicError"); name != nil {
			return name.Type()
		}
	}
	return nil
}

// recovered writes gen.recovered, which is Go's recover. The runtime only has the text of a panic with
// a string, and of its own errors.
func (t *Translator) recovered() string {
	if !t.usesRecover {
		t.usesRecover = true
		text, own := t.typeID(types.Typ[types.String]), t.typeID(types.Typ[types.String])
		if e := t.prog.panicError(); e != nil {
			own = t.typeID(e)
		}
		fmt.Fprintf(&t.file("gen", "recover").body, `
/// recover()
pub fn recovered() -> rt.Iface needs { rt.Go } {
    let (panicking, v, text) = rt.recovered()
    if panicking && v.t == 0 {
        return rt.Iface { t: if rt.is_own_error(text) { %d } else { %d }, k: 1, d: text.v }
    }
    v
}
`, own, text)
	}
	return "gen.recovered()"
}
