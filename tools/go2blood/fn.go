package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// fn is one Blood function while it is written: a Go function or a function literal in one.
type fn struct {
	t      *Translator
	pkg    *Package
	ns     string
	name   string // for the names of the literals inside
	subst  Subst
	parent *fn
	top    *fn

	sig        *types.Signature
	results    []*types.Var // named results
	outResults bool         // the results go to the heap: see splitResults
	locals     map[*types.Var]*local
	vars       *varUse // shared by a function and its literals

	captured []*types.Var // variables of the outer functions, in the order of the environment
	body     strings.Builder
	depth    int
	pre      []string // statements that must run before the one that is written now
	temps    int      // only in top
	lits     int      // only in top
	jumps    []*jump
	busy     []string // names that the loops around the current statement use at their end
	hoisted  map[ast.Expr]string
	views    map[ast.Expr]bool // see view
	pinning  bool              // set while pin looks for a place: indexes of local arrays get names

	comments    []*ast.CommentGroup     // not yet written
	catching    bool                    // see recover.go
	deferList   *types.Var              // see defer.go
	deferOnce   map[*ast.DeferStmt]bool // those that can't run a second time
	bloodDefers bool                    // Blood's defer runs the deferred calls
	ends        []string                // statements at the end of the function, in front of each return
	framed      bool                    // it may have a frame: see escape.go
	frame       int64                   // the size of the frame, in units of 8 bytes
	end         token.Pos               // of the Go function; only in top
	maybeDefers []string                // declarations of the deferred calls in the outer statement that is written now
	yields      *yield                  // set in the body of a loop over a function
	lifted      []string                // finished functions of the literals inside; only in top
	known       map[*types.Var]int      // see known.go; only in top
}

// local is a Go variable in a Blood function. A boxed one lives in the heap.
type local struct {
	name  string
	typ   types.Type
	boxed bool
	stays bool   // boxed, but in the frame of its function: see escape.go
	room  string // where in the frame
}

// varUse says how the variables of one declared function are used.
type varUse struct {
	owner    map[*types.Var]ast.Node   // the function or literal that declares the variable
	assigned map[*types.Var]bool       // assigned after its declaration
	pointed  map[*types.Var]bool       // its address is taken
	captured map[*types.Var]bool       // used by a literal inside of its function
	in       map[*types.Var][]ast.Node // the literals that use it, and those around them
	implicit map[*types.Var]bool       // the variable of a type switch
}

func (c *fn) info() *types.Info { return c.pkg.Info }

func (c *fn) line(format string, args ...any) {
	c.body.WriteString(strings.Repeat("    ", c.depth))
	if len(args) > 0 {
		format = fmt.Sprintf(format, args...)
	}
	c.body.WriteString(format)
	c.body.WriteByte('\n')
}

// flush writes the statements that the last expression needs before it.
func (c *fn) flush() {
	pre := c.pre
	c.pre = nil
	for _, s := range pre {
		c.line("%s", s)
	}
}

// stmtText writes a statement after what its expressions need.
func (c *fn) emit(format string, args ...any) {
	c.flush()
	c.line(format, args...)
}

// Where a function returns. What it has to do there is only known at its end: see withEnds.
const (
	leaves   = "\x01"
	left     = "\x02"
	fallsOff = "\x03"
)

// ret returns a value, or nothing for "".
func (c *fn) ret(value string) { c.emit("%s", leaves+value+left) }

var (
	exits = regexp.MustCompile(`(?m)^( *)\x01([^\x02]*)\x02$|^( *)\x03\n`)
	plain = regexp.MustCompile(`^\w*$`)
)

// withEnds is the body with the function's ends in front of its returns. Blood's own defer would do the same, but
// takes some 25 instructions for it.
func (c *fn) withEnds() string {
	return exits.ReplaceAllStringFunc(c.body.String(), func(exit string) string {
		m := exits.FindStringSubmatch(exit)
		indent, value := m[1]+m[3], m[2]
		var lines []string
		if len(c.ends) > 0 && !plain.MatchString(value) {
			lines = append(lines, fmt.Sprintf("let ret_: %s = %s", strings.TrimPrefix(c.resultText(), " -> "), value))
			value = "ret_"
		}
		lines = append(lines, c.ends...)
		if !strings.HasSuffix(exit, "\n") {
			lines = append(lines, strings.TrimSpace("return "+value))
		}
		text := ""
		for _, l := range lines {
			text += indent + l + "\n"
		}
		if strings.HasSuffix(exit, "\n") {
			return text
		}
		return strings.TrimSuffix(text, "\n")
	})
}

// nested evaluates an expression that may not run, or may run many times: what it needs goes into a
// block of its own.
func (c *fn) nested(write func() string) string {
	outer := c.pre
	c.pre = nil
	text := write()
	if len(c.pre) > 0 {
		text = "{ " + strings.Join(c.pre, "; ") + "; " + text + " }"
	}
	c.pre = outer
	return text
}

var reservedNames = wordSet("rt gen lit go std native anon env frame_")

// function translates one reached function.
func (t *Translator) function(f *Func, k *known) {
	if f.Decl.Body == nil {
		return // a native: calls go to the runtime
	}
	sig := f.Obj.Signature()
	ns, name := t.funcName(f.Obj, f.Args, f.Recv)
	if k != nil {
		name += k.suffix
	}
	c := &fn{
		t: t, pkg: f.Pkg, ns: ns, name: strings.NewReplacer(".", "_", "r#", "").Replace(name), subst: f.Subst,
		locals: map[*types.Var]*local{}, hoisted: map[ast.Expr]string{}, framed: true, end: f.Decl.End(),
	}
	c.top = c
	if k != nil {
		c.known = k.ids
	}
	c.vars = c.analyze(f.Decl)
	c.comments = commentsIn(f.Pkg, f.Decl)
	c.sig = t.prog.apply(f.Subst, types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), false)).(*types.Signature)

	var in []string
	if f.Decl.Recv != nil {
		in = append(in, c.param(sig.Recv(), "recv_"))
	}
	for i := range sig.Params().Len() {
		in = append(in, c.param(sig.Params().At(i), fmt.Sprintf("p%d_", i)))
	}
	pos := t.prog.Fset.Position(f.Decl.Pos())
	head := fmt.Sprintf("\n// Go: %s:%d\n", filepath.Base(pos.Filename), pos.Line)
	if f.Decl.Doc != nil {
		for _, l := range comment([]*ast.CommentGroup{f.Decl.Doc}) {
			head += l + "\n"
		}
	}
	c.depth = 1
	c.funcBody(f.Decl.Body, f.Decl.Type)
	out := t.file(ns, strings.TrimSuffix(filepath.Base(pos.Filename), ".go"))
	out.body.WriteString(head)
	var typs []types.Type
	if f.Recv != nil {
		typs = append(typs, f.Recv)
	}
	name, results := c.splitResults(&out.body, name, in, append(typs, varTypes(c.sig.Params())...), c.sig)
	fmt.Fprintf(&out.body, "@overflow(wrap)\npub fn %s(%s)%s needs { rt.Go } {\n", name, strings.Join(in, ", ")+results, c.resultText())
	out.body.WriteString(c.openFrame())
	out.body.WriteString(c.withEnds())
	out.body.WriteString("}\n")
	for _, l := range c.lifted {
		out.body.WriteString(l)
	}
}

// splitResults deals with functions whose deferred calls may change the results after return. The body
// becomes a function of its own that writes the results to the heap. The one with the name of the
// function calls it and reads them.
// typs are the types of the parameters in.
func (c *fn) splitResults(out *strings.Builder, name string, in []string, typs []types.Type, sig *types.Signature) (inner, params string) {
	if !c.outResults {
		return name, ""
	}
	inner = c.name + "_body"
	var args, names []string
	for _, p := range in {
		arg, _, _ := strings.Cut(p, ":")
		args = append(args, arg)
	}
	names = append(names, args...)
	result := ""
	if sig.Results().Len() > 0 {
		result = " -> " + c.t.typ(sig.Results())
	}
	head := fmt.Sprintf("@overflow(wrap)\npub fn %s(%s)%s needs { rt.Go } {\n", name, strings.Join(in, ", "), result)
	var boxes strings.Builder
	for _, v := range c.results {
		l := c.locals[v]
		name := strings.TrimPrefix(l.name, "r#") + "_out"
		fmt.Fprintf(&boxes, "    let %s = %s\n", name, c.boxed(c.t.zero(l.typ), l.typ))
		args = append(args, name)
		names = append(names, l.name)
		typs = append(typs, types.NewPointer(l.typ))
		params += fmt.Sprintf(", %s: %s", l.name, c.t.typ(types.NewPointer(l.typ)))
	}
	if len(in) == 0 {
		params = strings.TrimPrefix(params, ", ")
	}
	var values []string
	for _, v := range c.results {
		l := c.locals[v]
		values = append(values, c.load(c.deref(strings.TrimPrefix(l.name, "r#")+"_out", l.typ)))
	}
	value := strings.Join(values, ", ")
	if len(values) > 1 {
		value = "(" + value + ")"
	}
	call := fmt.Sprintf("%s(%s)", inner, strings.Join(args, ", "))
	if c.catching {
		call = c.catchCall(out, inner, names, args, typs)
	}
	fmt.Fprintf(out, "%s%s    %s\n    return %s\n}\n\n", head, boxes.String(), call, value)
	return inner, params
}

func varTypes(t *types.Tuple) []types.Type {
	var list []types.Type
	for v := range t.Variables() {
		list = append(list, v.Type())
	}
	return list
}

func (c *fn) resultText() string {
	if c.sig.Results().Len() == 0 || c.outResults {
		return ""
	}
	return " -> " + c.t.typ(c.sig.Results())
}

// param declares a parameter. Blood's parameters can't be assigned, so a variable shadows those that are.
func (c *fn) param(v *types.Var, unnamed string) string {
	name := unnamed
	if v.Name() != "" && v.Name() != "_" {
		l := c.declare(v)
		name = l.name
		if l.boxed {
			c.pre = append(c.pre, fmt.Sprintf("let %s = %s", name, c.variable(l, name)))
		} else if c.vars.assigned[v] {
			c.pre = append(c.pre, fmt.Sprintf("let %s = %s", name, name))
		}
	}
	return name + ": " + c.t.typ(c.t.prog.apply(c.subst, v.Type()))
}

// boxed writes the creation of a heap variable with a value.
func (c *fn) boxed(value string, typ types.Type) string {
	if s := c.t.structOf(typ); s != nil {
		s.needNew = true
		return fmt.Sprintf("%sPtr.new_(%s)", s.qualified(), value)
	}
	return fmt.Sprintf("rt.Ptr.new<%s>(%s)", c.t.typ(typ), value)
}

// declare gives a Go variable its Blood name.
func (c *fn) declare(v *types.Var) *local {
	name := v.Name()
	if c.t.isNamespace(name) || reservedNames[name] {
		name += "_"
	}
	name = escape(name)
	if slices.Contains(c.busy, name) {
		name = strings.TrimPrefix(name, "r#") + c.tempName()
	}
	l := &local{name: name, typ: c.t.prog.apply(c.subst, v.Type())}
	l.boxed = c.vars.pointed[v] || c.vars.captured[v] && c.vars.assigned[v]
	l.stays = l.boxed && c.variableStays(v)
	c.locals[v] = l
	return l
}

func (t *Translator) isNamespace(name string) bool {
	if t.roots == nil {
		t.roots = map[string]bool{}
		for path := range t.prog.Packages {
			root, _, _ := strings.Cut(namespace(path), ".")
			t.roots[strings.TrimPrefix(root, "r#")] = true
		}
	}
	return t.roots[name]
}

// lookup finds a variable. One of an outer function is captured by every literal in between.
func (c *fn) lookup(v *types.Var) *local {
	if l := c.locals[v]; l != nil {
		return l
	}
	if c.parent == nil {
		panic(fmt.Sprintf("%s: %s is not declared", c.t.prog.Fset.Position(v.Pos()), v.Name()))
	}
	outer := c.parent.lookup(v)
	l := &local{name: outer.name, typ: outer.typ, boxed: outer.boxed}
	c.locals[v] = l
	c.captured = append(c.captured, v)
	return l
}

// funcBody writes the body of a function or literal.
func (c *fn) funcBody(body *ast.BlockStmt, typ *ast.FuncType) {
	if recovers(c.info(), body) {
		c.line("let direct_ = rt.direct()")
	}
	c.flush()
	c.catching = c.catches(body)
	c.outResults = c.catching || c.changesResults(body, typ)
	inLoop, stays := c.returnsInLoop(body)
	c.startDeferList(body)
	if typ.Results != nil {
		for _, field := range typ.Results.List {
			for _, name := range field.Names {
				v := c.info().Defs[name].(*types.Var)
				if name.Name == "_" {
					l := &local{name: c.tempName(), typ: c.t.prog.apply(c.subst, v.Type())}
					c.locals[v] = l
				} else {
					c.declare(v)
				}
				l := c.locals[v]
				c.results = append(c.results, v)
				if c.outResults || inLoop {
					// A name of its own, as returns set it where the result's name is shadowed.
					l.name = strings.TrimPrefix(l.name, "r#") + "_res"
					l.boxed = true
				}
			}
		}
	}
	if (c.catching || inLoop) && len(c.results) == 0 {
		c.nameResults(stays)
	}
	for _, v := range c.results {
		if l := c.locals[v]; c.outResults {
			break // they are parameters: see splitResults
		} else if l.boxed {
			c.line("let %s = %s", l.name, c.variable(l, c.t.zero(l.typ)))
		} else {
			c.line("let %s: %s = %s", l.name, c.t.typ(l.typ), c.t.zero(l.typ))
		}
	}
	c.stmts(body.List)
	c.writeComments(body.Rbrace)
	if endsWithReturn(body.List) {
		return
	}
	if c.sig.Results().Len() > 0 && !c.outResults {
		c.line("%s", c.t.zero(c.sig.Results())) // not reached
	} else {
		c.line("%s", fallsOff)
	}
}

// changesResults says if a deferred function can change a named result after a return.
func (c *fn) changesResults(body *ast.BlockStmt, typ *ast.FuncType) bool {
	if typ.Results == nil {
		return false
	}
	shared := false
	for _, field := range typ.Results.List {
		for _, name := range field.Names {
			v, ok := c.info().Defs[name].(*types.Var)
			shared = shared || ok && (c.vars.captured[v] || c.vars.pointed[v])
		}
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeferStmt:
			found = shared
		}
		return !found
	})
	return found
}

// returnsInLoop says if a loop over a function has a return: its body is a function that sets the results. And
// it says if no such function outlives this one: see escape.go.
func (c *fn) returnsInLoop(body *ast.BlockStmt) (found, stays bool) {
	stays = true
	var inLoop func(n ast.Node, in bool)
	inLoop = func(n ast.Node, in bool) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				found = found || in
			case *ast.RangeStmt:
				if _, ok := c.typeOf(n.X).Underlying().(*types.Signature); ok {
					stays = stays && c.staysAt(n.Pos())
					inLoop(n.Body, true)
					return false
				}
			}
			return true
		})
	}
	inLoop(body, false)
	return found && c.sig.Results().Len() > 0, stays
}

func endsWithReturn(list []ast.Stmt) bool {
	if len(list) == 0 {
		return false
	}
	for _, r := range gotoRegions(list) {
		if r.to == len(list) {
			return false // the return is in a loop
		}
	}
	_, ok := list[len(list)-1].(*ast.ReturnStmt)
	return ok
}

// baseVar gives the variable that e is a part of: x for x.f[1]. It is nil if e is somewhere else in memory.
func (c *fn) baseVar(e ast.Expr) *types.Var {
	info := c.info()
	for {
		switch x := ast.Unparen(e).(type) {
		case *ast.Ident:
			v, _ := info.ObjectOf(x).(*types.Var)
			return v
		case *ast.SelectorExpr:
			sel := info.Selections[x]
			if sel == nil || sel.Kind() != types.FieldVal || sel.Indirect() {
				return nil
			}
			if _, ptr := c.t.prog.apply(c.subst, info.TypeOf(x.X)).Underlying().(*types.Pointer); ptr {
				return nil
			}
			e = x.X
		case *ast.IndexExpr:
			if _, ok := c.t.prog.apply(c.subst, info.TypeOf(x.X)).Underlying().(*types.Array); !ok {
				return nil
			}
			e = x.X
		default:
			return nil
		}
	}
}

// analyze finds out which variables change, are captured, or have their address taken.
func (c *fn) analyze(root ast.Node) *varUse {
	u := &varUse{map[*types.Var]ast.Node{}, map[*types.Var]bool{}, map[*types.Var]bool{}, map[*types.Var]bool{}, map[*types.Var][]ast.Node{}, map[*types.Var]bool{}}
	info := c.info()
	var funcs []ast.Node
	assign := func(e ast.Expr) {
		if v := c.baseVar(e); v != nil {
			u.assigned[v] = true
		}
	}
	var visit func(n ast.Node) bool
	enter := func(f ast.Node, parts ...ast.Node) {
		funcs = append(funcs, f)
		for _, p := range parts {
			ast.Inspect(p, visit)
		}
		funcs = funcs[:len(funcs)-1]
	}
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			enter(n, n.Type, n.Body)
			return false
		case *ast.RangeStmt:
			if _, ok := c.t.prog.apply(c.subst, info.TypeOf(n.X)).Underlying().(*types.Signature); ok {
				ast.Inspect(n.X, visit)
				if n.Tok == token.ASSIGN {
					for _, e := range []ast.Expr{n.Key, n.Value} {
						if e != nil {
							assign(e)
						}
					}
				}
				parts := []ast.Node{}
				if n.Key != nil {
					parts = append(parts, n.Key)
				}
				if n.Value != nil {
					parts = append(parts, n.Value)
				}
				enter(n, append(parts, n.Body)...)
				return false
			}
			if n.Tok == token.ASSIGN {
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if e != nil {
						assign(e)
					}
				}
			}
		case *ast.AssignStmt:
			for _, e := range n.Lhs {
				if id, ok := e.(*ast.Ident); ok && info.Defs[id] != nil {
					continue
				}
				assign(e)
			}
		case *ast.IncDecStmt:
			assign(n.X)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				if v := c.baseVar(n.X); v != nil {
					u.pointed[v] = true
				}
			}
		case *ast.SliceExpr:
			if _, ok := c.t.prog.apply(c.subst, info.TypeOf(n.X)).Underlying().(*types.Array); ok {
				if v := c.baseVar(n.X); v != nil {
					u.pointed[v] = true
				}
			}
		case *ast.SelectorExpr:
			if c.pointerMethod(n) {
				if v := c.baseVar(n.X); v != nil {
					u.pointed[v] = true
				}
			}
		case *ast.Ident:
			if v, ok := info.Defs[n].(*types.Var); ok && !v.IsField() {
				u.owner[v] = funcs[len(funcs)-1]
			} else if v, ok := info.Uses[n].(*types.Var); ok {
				if owner := u.owner[v]; owner != nil && owner != funcs[len(funcs)-1] {
					u.captured[v] = true
					for i := len(funcs) - 1; funcs[i] != owner; i-- {
						if !slices.Contains(u.in[v], funcs[i]) {
							u.in[v] = append(u.in[v], funcs[i])
						}
					}
				}
			}
		case *ast.CaseClause:
			if v, ok := info.Implicits[n].(*types.Var); ok {
				u.owner[v] = funcs[len(funcs)-1]
				u.implicit[v] = true
			}
		}
		return true
	}
	if d, ok := root.(*ast.FuncDecl); ok {
		parts := []ast.Node{d.Type, d.Body}
		if d.Recv != nil {
			parts = append([]ast.Node{d.Recv}, parts...)
		}
		enter(root, parts...)
	} else {
		enter(root, root)
	}
	return u
}

// pointerMethod says if x.M takes the address of x by itself.
func (c *fn) pointerMethod(e *ast.SelectorExpr) bool {
	sel := c.info().Selections[e]
	if sel == nil || sel.Kind() != types.MethodVal {
		return false
	}
	recv := c.t.prog.apply(c.subst, sel.Recv())
	if _, ptr := recv.Underlying().(*types.Pointer); ptr || types.IsInterface(recv) {
		return false
	}
	obj, _, indirect := types.LookupFieldOrMethod(recv, true, sel.Obj().Pkg(), sel.Obj().Name())
	method, ok := obj.(*types.Func)
	if !ok || indirect {
		return false
	}
	_, ptr := types.Unalias(method.Signature().Recv().Type()).(*types.Pointer)
	return ptr
}

func commentsIn(p *Package, n ast.Node) []*ast.CommentGroup {
	for _, f := range p.Files {
		if f.FileStart <= n.Pos() && n.Pos() < f.FileEnd {
			var in []*ast.CommentGroup
			for _, g := range f.Comments {
				if g.Pos() > n.Pos() && g.End() <= n.End() {
					in = append(in, g)
				}
			}
			return in
		}
	}
	return nil
}

// writeComments writes the comments of the source up to a position.
func (c *fn) writeComments(until token.Pos) {
	top := c.top
	n := 0
	for n < len(top.comments) && top.comments[n].Pos() < until {
		n++
	}
	if n > 0 {
		lines := comment(top.comments[:n])
		top.comments = top.comments[n:]
		for _, l := range lines {
			c.line("%s", l)
		}
	}
}
