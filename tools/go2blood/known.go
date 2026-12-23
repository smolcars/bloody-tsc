package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Small functions often take a function: core.Filter, or a scanner's loop over the characters that something is true
// of. A call that says which function gets a copy of the small one that calls it directly. LLVM then puts it into the
// loop. Without the copy each round looks up the function by its number and calls it.

// known is a copy of a function for calls that pass these functions: the number of each in its signature.
type known struct {
	f      *Func
	ids    map[*types.Var]int
	suffix string
}

// maxKnown is how many syntax nodes a function may have to be copied.
const maxKnown = 150

// funcOf is a function value whose number is in the text.
var funcOf = regexp.MustCompile(`^rt\.Func\.of\((\d+), `)

// knownCopy gives the end of the name of the copy of f for these arguments, or "".
func (c *fn) knownCopy(f *Func, args []string) string {
	if f == nil || f.Decl == nil || f.Decl.Body == nil {
		return ""
	}
	params := f.Obj.Signature().Params()
	k := &known{f: f, ids: map[*types.Var]int{}}
	for i := range min(params.Len(), len(args)) {
		if _, ok := params.At(i).Type().Underlying().(*types.Signature); !ok {
			continue
		}
		m := funcOf.FindStringSubmatch(args[i])
		if m == nil {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		// A copy has literals of its own. With copies for them this could go on forever.
		if c.top.known != nil && !slices.Contains(c.top.knownIDs(), id) {
			continue
		}
		k.ids[params.At(i)] = id
		k.suffix += fmt.Sprintf("_with%d_%d", i, id)
	}
	if len(k.ids) == 0 || !c.t.copies(f.Decl, f.Pkg) {
		return ""
	}
	if key := f.Key + k.suffix; !c.t.knownKeys[key] {
		c.t.knownKeys[key] = true
		c.t.knownOrder = append(c.t.knownOrder, k)
	}
	return k.suffix
}

func (c *fn) knownIDs() []int {
	var ids []int
	for _, id := range c.known {
		ids = append(ids, id)
	}
	return ids
}

// copies says if a function is small, and calls a parameter that never changes, or gives it to such a function. One
// that defers something does too much else for a copy to matter.
func (t *Translator) copies(f *ast.FuncDecl, pkg *Package) bool {
	if yes, ok := t.copied[f]; ok {
		return yes
	}
	t.copied[f] = false // for a function that calls itself
	info := pkg.Info
	vars := (&fn{t: t, pkg: pkg}).analyze(f.Body)
	for _, field := range f.Type.Params.List {
		for _, name := range field.Names {
			v, _ := info.Defs[name].(*types.Var)
			if _, isFunc := info.TypeOf(field.Type).Underlying().(*types.Signature); isFunc && (vars.assigned[v] || vars.pointed[v]) {
				return false
			}
		}
	}
	isParam := func(e ast.Expr) bool {
		typ := info.TypeOf(e)
		if typ == nil {
			return false
		}
		_, isFunc := typ.Underlying().(*types.Signature)
		id, isName := ast.Unparen(e).(*ast.Ident)
		if !isFunc || !isName {
			return false
		}
		for _, field := range f.Type.Params.List {
			for _, name := range field.Names {
				if info.Defs[name] == info.Uses[id] {
					return true
				}
			}
		}
		return false
	}
	nodes, calls, defers := 0, false, false
	ast.Inspect(f.Body, func(n ast.Node) bool {
		if n != nil {
			nodes++
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			calls = calls || isParam(n.Fun)
			for _, a := range n.Args {
				calls = calls || isParam(a) && t.copiesCallee(n.Fun, info)
			}
		case *ast.DeferStmt:
			defers = true
		}
		return true
	})
	t.copied[f] = calls && !defers && nodes <= maxKnown
	return t.copied[f]
}

func (t *Translator) copiesCallee(fun ast.Expr, info *types.Info) bool {
	var id *ast.Ident
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return false
	}
	obj, ok := info.Uses[id].(*types.Func)
	if !ok {
		return false
	}
	d := t.reach.decls[obj.Origin()]
	return d != nil && d.Body != nil && t.copies(d, t.prog.Packages[obj.Pkg().Path()])
}

// knownFunc is the number of the function that a parameter of this copy always has.
func (c *fn) knownFunc(e ast.Expr) (*types.Var, int) {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || c.top.known == nil {
		return nil, 0
	}
	v, _ := c.info().Uses[id].(*types.Var)
	return v, c.top.known[v]
}

var (
	argName = regexp.MustCompile(`\ba\d+\b`)
	envName = regexp.MustCompile(`\bf\.env\(\)`)
)

// callKnown writes a call of a function value whose function is known.
func (c *fn) callKnown(v *types.Var, id int, sig *types.Signature, args []string) string {
	call := c.t.sigOf(sig).targets[id-1]
	var b strings.Builder
	b.WriteString("{ ")
	names := map[string]string{}
	for i, a := range args {
		name := c.tempName()
		names[fmt.Sprintf("a%d", i)] = name
		fmt.Fprintf(&b, "let %s: %s = %s; ", name, c.t.typ(sig.Params().At(i).Type()), a)
	}
	call = argName.ReplaceAllStringFunc(call, func(a string) string { return names[a] })
	b.WriteString(envName.ReplaceAllString(call, c.load(c.varPlace(v))+".env()"))
	b.WriteString(" }")
	return b.String()
}
