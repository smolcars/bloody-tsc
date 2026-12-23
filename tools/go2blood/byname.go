package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Methods that a program finds by name: MethodByName("Equal") of package reflect. Like Go's linker, the
// translator looks at the argument and keeps the methods that it can mean. The table of types lists
// them, each with two function values: x.M and T.M.

// byName is what the program can look for: a name, or the start of one, and "" for any name.
type byName struct {
	name  string
	start bool
	done  int // how many of the types in Reach.typeOrder have their methods reached
}

// matches says if this can mean a method. With only the start of a name, methods that come from an
// embedded field do not count: each node of the syntax tree has all of ast.Node's, too many to list. Package
// reflect finds them in the field.
func (b *byName) matches(m *types.Selection) bool {
	return m.Obj().Name() == b.name || b.start && len(m.Index()) == 1 && strings.HasPrefix(m.Obj().Name(), b.name)
}

// lookup notes a use of MethodByName. call is nil for one without a call: that can look for any name.
func (r *Reach) lookup(p *Package, sel *ast.SelectorExpr, call *ast.CallExpr) {
	if sel.Sel.Name != "MethodByName" || p.Path == "reflect" || r.lookups[sel] {
		return
	}
	if obj := p.Info.Uses[sel.Sel]; obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != "reflect" {
		return
	}
	r.lookups[sel] = true
	b := byName{start: true}
	var arg ast.Expr
	if call != nil {
		arg = ast.Unparen(call.Args[0])
	}
	if v := p.Info.Types[arg].Value; v != nil {
		b = byName{name: constant.StringVal(v)}
	} else if sum, ok := arg.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		if v := p.Info.Types[sum.X].Value; v != nil {
			b.name = constant.StringVal(v)
		}
	}
	if !slices.ContainsFunc(r.byName, func(o *byName) bool { return o.name == b.name && o.start == b.start }) {
		r.byName = append(r.byName, &b)
	}
}

// reachByName reaches the methods with such names of all types in the program.
func (r *Reach) reachByName() {
	for _, b := range r.byName {
		for ; b.done < len(r.typeOrder); b.done++ {
			t := r.typeOrder[b.done]
			if types.IsInterface(t) {
				continue
			}
			for _, m := range r.methodsByName(types.NewPointer(t)) {
				r.method(types.NewPointer(t), m.Pkg(), m.Name(), nil)
			}
		}
	}
}

// methodsByName lists the methods of a type that the program can find by name, sorted.
func (r *Reach) methodsByName(t types.Type) []*types.Func {
	if len(r.byName) == 0 || types.IsInterface(t) {
		return nil
	}
	var list []*types.Func
	for sel := range types.NewMethodSet(t).Methods() {
		m := sel.Obj().(*types.Func)
		if !m.Exported() || m.Signature().TypeParams().Len() > 0 {
			continue
		}
		if slices.ContainsFunc(r.byName, func(b *byName) bool { return b.matches(sel) }) {
			list = append(list, m)
		}
	}
	return list
}

// listsMethods says if the table of types needs methods.
func (t *Translator) listsMethods() bool {
	return len(t.reach.byName) > 0 || t.reach.Funcs["reflect.(*rtype).Method"] != nil
}

// bound gives the type of x.M and of T.M.
func bound(recv types.Type, m *types.Func) (value, expr *types.Signature) {
	sig := m.Signature()
	params := []*types.Var{types.NewParam(token.NoPos, nil, "", recv)}
	params = append(params, slices.Collect(sig.Params().Variables())...)
	return types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic()),
		types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), sig.Results(), sig.Variadic())
}

// numberMethods numbers the types of the methods in the table.
func (t *Translator) numberMethods(typ types.Type) {
	if i, ok := typ.Underlying().(*types.Interface); ok {
		for m := range i.Methods() {
			value, _ := bound(typ, m)
			t.typeID(value)
		}
	}
	for _, m := range t.reach.methodsByName(typ) {
		if t.calls(typ, m) {
			value, expr := bound(typ, m)
			t.typeID(value)
			t.typeID(expr)
		}
	}
}

// methodValues gives the numbers of the functions x.M, with x as its environment, and T.M.
func (t *Translator) methodValues(typ types.Type, m *types.Func) (value, expr int) {
	at := &fn{t: t, ns: "gen", vars: &varUse{}}
	at.top = at
	valueSig, exprSig := bound(typ, m)
	call := func(self string, args []string) string {
		return at.callMethod(place{kind: isValue, text: self, typ: typ}, m.Pkg(), m.Name(), nil, func() []string { return args }, m.Pos())
	}
	self := fmt.Sprintf("rt.load<%s>(rt.addr(f.env()))", t.typ(typ))
	if isPointer(typ) {
		self = t.typ(typ) + " { h: f.env() }"
	}
	names := paramNames(exprSig.Params().Len())
	return t.sigOf(valueSig).target(call(self, names[:len(names)-1])), t.sigOf(exprSig).target(call("a0", names[1:]))
}
