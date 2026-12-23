package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

func (c *fn) call(e *ast.CallExpr) string {
	fun := ast.Unparen(e.Fun)
	if c.info().Types[fun].IsType() {
		text := c.convert(c.typeOf(e), e.Args[0])
		if bytes, ok := strings.CutPrefix(text, "rt.Str.from_bytes("); ok && c.views[e] {
			return "rt.Str.unsafe_of(" + bytes
		}
		return text
	}
	if name := builtinName(c.info(), fun); name != "" {
		if c.spreads(e) != nil && name != "print" && name != "println" {
			return c.call(c.wrapBuiltin(e))
		}
		return c.builtin(name, e)
	}
	sig := c.typeOf(fun).Underlying().(*types.Signature)
	if len(e.Args) == 1 && sig.Params().Len() > 0 {
		if tuple, ok := c.typeOf(e.Args[0]).(*types.Tuple); ok && tuple.Len() > 1 {
			return c.spread(e, sig, tuple)
		}
	}
	return c.invoke(fun, func() []string { return c.args(sig, e.Args, e.Ellipsis.IsValid(), e.Lparen) })
}

// spread writes f(g()) where g gives several values.
func (c *fn) spread(e *ast.CallExpr, sig *types.Signature, tuple *types.Tuple) string {
	names := make([]string, tuple.Len())
	for i := range names {
		names[i] = c.tempName()
	}
	head := fmt.Sprintf("let (%s) = %s", strings.Join(names, ", "), c.value(e.Args[0], true))
	call := c.invoke(ast.Unparen(e.Fun), func() []string {
		var args, rest []string
		for i, name := range names {
			if sig.Variadic() && i >= sig.Params().Len()-1 {
				elem := sig.Params().At(sig.Params().Len() - 1).Type().Underlying().(*types.Slice).Elem()
				rest = append(rest, c.converted(name, tuple.At(i).Type(), elem))
				continue
			}
			args = append(args, c.converted(name, tuple.At(i).Type(), sig.Params().At(i).Type()))
		}
		if sig.Variadic() {
			args = append(args, c.sliceOf(sig.Params().At(sig.Params().Len()-1).Type(), rest, token.NoPos))
		}
		return args
	})
	return "{ " + head + "; " + call + " }"
}

// invoke writes a call of whatever fun is.
func (c *fn) invoke(fun ast.Expr, args func() []string) string {
	generic := fun // x.method[T](..): the selector has the type arguments
	switch f := fun.(type) {
	case *ast.IndexExpr:
		generic = ast.Unparen(f.X)
	case *ast.IndexListExpr:
		generic = ast.Unparen(f.X)
	}
	if sel, ok := generic.(*ast.SelectorExpr); ok && c.info().Selections[sel] != nil && c.info().Selections[sel].Kind() == types.MethodVal {
		fun = sel
	}
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if sel := c.info().Selections[f]; sel != nil {
			switch sel.Kind() {
			case types.MethodVal:
				return c.callMethod(c.place(f.X), sel.Obj().Pkg(), sel.Obj().Name(), c.instance(f.Sel), args, f.Pos())
			case types.MethodExpr:
				list := args()
				recv := c.t.prog.apply(c.subst, sel.Recv())
				return c.callMethod(place{kind: isValue, text: list[0], typ: recv}, sel.Obj().Pkg(), sel.Obj().Name(), c.instance(f.Sel), func() []string { return list[1:] }, f.Pos())
			}
		}
	case *ast.FuncLit:
		name, env := c.lift(f)
		return name + "(" + strings.Join(append([]string{env}, args()...), ", ") + ")"
	}
	if name, ok := c.staticFunc(fun); ok {
		list := args()
		return name + c.knownCopy(c.declared(fun), list) + "(" + strings.Join(list, ", ") + ")"
	}
	sig := c.typeOf(fun).Underlying().(*types.Signature)
	if v, id := c.knownFunc(fun); id != 0 {
		return c.callKnown(v, id, sig, args())
	}
	s := c.t.sigOf(sig)
	return "gen." + s.name + "(" + strings.Join(append([]string{c.value(fun, true)}, args()...), ", ") + ")"
}

// staticFunc names the function that an expression stands for, if it is a declared one.
func (c *fn) staticFunc(fun ast.Expr) (string, bool) {
	var id *ast.Ident
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		if c.info().Selections[f] != nil {
			return "", false
		}
		id = f.Sel
	case *ast.IndexExpr:
		return c.staticFunc(f.X)
	case *ast.IndexListExpr:
		return c.staticFunc(f.X)
	default:
		return "", false
	}
	obj, ok := c.info().Uses[id].(*types.Func)
	if !ok {
		return "", false
	}
	return c.funcRef(obj.Origin(), c.instance(id), nil), true
}

// declared finds the function for which staticFunc gives the name.
func (c *fn) declared(fun ast.Expr) *Func {
	var id *ast.Ident
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.IndexExpr:
		return c.declared(f.X)
	case *ast.IndexListExpr:
		return c.declared(f.X)
	}
	obj := c.info().Uses[id].(*types.Func).Origin()
	return c.t.reach.Funcs[c.t.reach.instanceKey(obj, c.instance(id))]
}

// instance gives the type arguments of a generic function or method where it is used.
func (c *fn) instance(id *ast.Ident) []types.Type { return c.t.reach.instance(c.info(), c.subst, id) }

// funcRef names a function for a call from here.
func (c *fn) funcRef(obj *types.Func, args []types.Type, recv types.Type) string {
	if native := c.t.native(obj); native != "" {
		if len(args) > 0 {
			var list []string
			for _, a := range args {
				list = append(list, c.t.typ(a))
			}
			native += "<" + strings.Join(list, ", ") + ">"
		}
		return native
	}
	// Always with the namespace: inside of a method a short name can mean another method of the type.
	ns, name := c.t.funcName(obj, args, recv)
	return ns + "." + name
}

// native gives the runtime function that a Go function without a body stands for. Its comment says it:
// //blood:rt.sqrt
func (t *Translator) native(obj *types.Func) string {
	if name, ok := t.natives[obj]; ok {
		return name
	}
	name := t.reach.skip[t.reach.funcKey(obj)]
	if d := t.reach.decls[obj]; name == "" && d != nil {
		name = directive(d, "//blood:")
	}
	t.natives[obj] = name
	return name
}

// directive gives what follows the prefix in a line of the comment of a function.
func directive(d *ast.FuncDecl, prefix string) string {
	if d.Doc != nil {
		for _, line := range d.Doc.List {
			if rest, ok := strings.CutPrefix(line.Text, prefix); ok {
				return strings.TrimSpace(rest)
			}
		}
	}
	return ""
}

// callMethod calls a method on what is at p. It follows embedded fields to the one with the method.
// own are the type arguments of the method itself, if it is generic.
func (c *fn) callMethod(p place, pkg *types.Package, name string, own []types.Type, args func() []string, pos token.Pos) string {
	obj, index, _ := types.LookupFieldOrMethod(p.typ, true, pkg, name)
	method, ok := obj.(*types.Func)
	if !ok {
		panic(fmt.Sprintf("%s: no method %s on %s", c.t.prog.Fset.Position(pos), name, p.typ))
	}
	p = c.follow(p, index[:len(index)-1])
	recv := types.Unalias(p.typ)
	if ptr, ok := recv.Underlying().(*types.Pointer); ok {
		recv = types.Unalias(ptr.Elem())
	}
	if i, ok := recv.Underlying().(*types.Interface); ok {
		d := c.t.dispatch(i, method, method.Signature())
		return "gen." + d.name + "(" + strings.Join(append([]string{c.load(p)}, args()...), ", ") + ")"
	}
	named := recv.(*types.Named)
	origin := method.Origin()
	_, wantPtr := types.Unalias(origin.Signature().Recv().Type()).(*types.Pointer)
	var self string
	switch {
	case isPointer(p.typ) && wantPtr:
		self = c.load(p)
	case isPointer(p.typ):
		self = c.load(c.deref(c.load(p), named))
	case wantPtr:
		self = c.addressOf(p, pos)
	default:
		self = c.load(p)
	}
	if native := c.t.native(origin); native != "" {
		return native + "(" + strings.Join(append([]string{self}, args()...), ", ") + ")"
	}
	recvType := types.Type(named)
	if wantPtr {
		recvType = types.NewPointer(named)
	}
	ns, full := c.t.funcName(origin, own, recvType)
	list := args()
	if len(own) == 0 {
		fn, inst, _ := c.t.reach.methodInstance(recvType, pkg, name)
		full += c.knownCopy(c.t.reach.Funcs[c.t.reach.instanceKey(fn, inst)], list)
	}
	if _, isStruct := named.Underlying().(*types.Struct); isStruct && !ambiguousMethods[name] {
		if method := full[strings.LastIndexByte(full, '.'):]; !looksLikeType(self, method[1:]) {
			return paren(self) + method + "(" + strings.Join(list, ", ") + ")"
		}
	}
	return ns + "." + full + "(" + strings.Join(append([]string{self}, list...), ", ") + ")"
}

func (c *fn) args(sig *types.Signature, list []ast.Expr, ellipsis bool, lparen token.Pos) []string {
	var out []string
	n := sig.Params().Len()
	for i, e := range list {
		if sig.Variadic() && !ellipsis && i >= n-1 {
			break
		}
		out = append(out, c.slot(e, sig.Params().At(i).Type()))
	}
	if sig.Variadic() && !ellipsis {
		slice := sig.Params().At(n - 1).Type()
		var rest []string
		for _, e := range list[min(n-1, len(list)):] {
			rest = append(rest, c.slot(e, slice.Underlying().(*types.Slice).Elem()))
		}
		out = append(out, c.sliceOf(slice, rest, lparen))
	}
	return out
}

// sliceOf writes a new slice. pos is where Go makes it.
func (c *fn) sliceOf(slice types.Type, elems []string, pos token.Pos) string {
	elem := slice.Underlying().(*types.Slice).Elem()
	if len(elems) == 0 {
		return c.t.zero(slice)
	}
	if c.staysAt(pos) {
		size, _ := c.t.sizeof(elem)
		if room, ok := c.room(size * int64(len(elems))); ok {
			return fmt.Sprintf("rt.slice_at<%s>(%s, [%s])", c.t.typ(elem), room, joinLong(elems))
		}
	}
	return fmt.Sprintf("rt.slice_of<%s>([%s])", c.t.typ(elem), joinLong(elems))
}

// joinLong puts the elements of a long list on lines of their own.
func joinLong(elems []string) string {
	if len(elems) < 16 {
		return strings.Join(elems, ", ")
	}
	var b strings.Builder
	width := 0
	for i, e := range elems {
		if i > 0 {
			b.WriteByte(',')
			if width += len(e); width > 100 {
				b.WriteByte('\n')
				width = len(e)
			} else {
				b.WriteByte(' ')
			}
		}
		b.WriteString(e)
	}
	return b.String()
}

func (c *fn) builtin(name string, e *ast.CallExpr) string {
	switch name {
	case "len", "cap":
		typ := c.typeOf(e.Args[0])
		if ptr, ok := typ.Underlying().(*types.Pointer); ok {
			typ = ptr.Elem()
		}
		if arr, ok := typ.Underlying().(*types.Array); ok {
			if c.calls(e.Args[0]) {
				return fmt.Sprintf("{ let _ = %s; %di64 }", c.expr(e.Args[0]), arr.Len())
			}
			return fmt.Sprintf("%di64", arr.Len())
		}
		return paren(c.expr(e.Args[0])) + "." + name + "()"
	case "append":
		return c.appendCall(e)
	case "copy":
		elem := c.typeOf(e.Args[0]).Underlying().(*types.Slice).Elem()
		if _, ok := c.typeOf(e.Args[1]).Underlying().(*types.Slice); !ok {
			return fmt.Sprintf("rt.copy_str(%s, %s)", c.expr(e.Args[0]), c.expr(e.Args[1]))
		}
		return fmt.Sprintf("rt.Slice.copy_from<%s>(%s, %s)", c.t.typ(elem), c.expr(e.Args[0]), c.expr(e.Args[1]))
	case "delete":
		m := c.typeOf(e.Args[0]).Underlying().(*types.Map)
		return paren(c.expr(e.Args[0])) + ".delete(" + c.slot(e.Args[1], m.Key()) + ")"
	case "clear":
		return paren(c.expr(e.Args[0])) + ".clear()"
	case "close":
		return paren(c.expr(e.Args[0])) + ".close()"
	case "make":
		return c.makeCall(e)
	case "new":
		if c.info().Types[ast.Unparen(e.Args[0])].IsType() {
			typ := c.typeOf(e.Args[0])
			return c.boxedAt(c.t.zero(typ), typ, c.staysAt(e.Lparen))
		}
		typ := types.Default(c.typeOf(e.Args[0]))
		return c.boxedAt(c.to(e.Args[0], typ, false), typ, c.staysAt(e.Lparen))
	case "min", "max":
		typ := c.typeOf(e)
		text := c.to(e.Args[0], typ, true)
		for _, a := range e.Args[1:] {
			text = fmt.Sprintf("rt.%s_%s(%s, %s)", name, strings.TrimPrefix(c.t.typ(typ), "rt."), text, c.to(a, typ, true))
		}
		return text
	case "panic":
		v := c.slot(e.Args[0], types.NewInterfaceType(nil, nil))
		if mayBeNil(c.typeOf(e.Args[0])) {
			typ := c.t.prog.nilError()
			v = fmt.Sprintf("{ let v_ = %s; if v_.t == 0 { %s } else { v_ } }", v, c.t.toIface(typ, "rt.Ptr.new<u64>(0)"))
		}
		return "gen.panic_value(" + v + ")"
	case "complex", "real", "imag":
		return c.complexBuiltin(name, e)
	case "recover":
		if c.yields != nil {
			c.t.problem(e.Pos(), "recover in a loop over a function")
		}
		return c.t.recovered()
	case "print", "println":
		return c.printCall(e, name == "println")
	case "Sizeof":
		size, _ := c.t.sizeof(c.typeOf(e.Args[0]))
		return fmt.Sprintf("%du64", size)
	case "String":
		if call, ok := ast.Unparen(e.Args[0]).(*ast.CallExpr); ok && builtinName(c.info(), call.Fun) == "SliceData" {
			return "rt.Str.unsafe_of(" + c.sliceLen(call.Args[0], e.Args[1]) + ")"
		}
		if b := firstByteOf(e.Args[0]); b != nil {
			name := c.tempName() // it panics if there is none
			return fmt.Sprintf("{ let %s = %s; let _ = %[1]s.at(0); rt.Str.unsafe_of(%[1]s.sub(0, %[3]s)) }", name, c.expr(b), c.index(e.Args[1]))
		}
		return fmt.Sprintf("rt.str_at(%s, %s)", c.expr(e.Args[0]), c.index(e.Args[1]))
	case "Slice":
		if call, ok := ast.Unparen(e.Args[0]).(*ast.CallExpr); ok && builtinName(c.info(), call.Fun) == "StringData" {
			return paren(c.expr(call.Args[0])) + ".unsafe_bytes().first(" + c.index(e.Args[1]) + ")"
		}
		elem := c.typeOf(e.Args[0]).Underlying().(*types.Pointer).Elem()
		return fmt.Sprintf("rt.slice_at<%s>(%s, %s)", c.t.typ(elem), c.expr(e.Args[0]), c.index(e.Args[1]))
	case "StringData":
		return "rt.str_data(" + c.expr(e.Args[0]) + ")"
	case "SliceData":
		elem := c.typeOf(e.Args[0]).Underlying().(*types.Slice).Elem()
		return fmt.Sprintf("rt.slice_data<%s>(%s)", c.t.typ(elem), c.expr(e.Args[0]))
	}
	c.t.problem(e.Pos(), "builtin %s", name)
	return "rt.panic(rt.Str {})"
}

// printCall writes print or println.
func (c *fn) printCall(e *ast.CallExpr, line bool) string {
	list := []string{}
	add := func(x string, typ types.Type) {
		if len(list) > 0 && line {
			list = append(list, `rt.Str.of(" ")`)
		}
		b, _ := typ.Underlying().(*types.Basic)
		switch {
		case b != nil && b.Info()&types.IsString != 0:
		case b != nil && b.Info()&types.IsBoolean != 0:
			x = "if " + x + ` { rt.Str.of("true") } else { rt.Str.of("false") }`
		case b != nil && b.Info()&types.IsInteger != 0 && b.Info()&types.IsUnsigned == 0:
			x = "rt.Str.from_i64(" + convertNumber(x, c.t.typ(typ), "i64") + ")"
		case b != nil && b.Info()&types.IsInteger != 0:
			x = "{ let n_ = " + x + `; rt.Str.of("${n_}") }`
		default:
			c.t.problem(e.Pos(), "print of %s", typ)
			x = `rt.Str.of("?")`
		}
		list = append(list, x)
	}
	head := ""
	if tuple := c.spreads(e); tuple != nil {
		names := make([]string, tuple.Len())
		for i := range names {
			names[i] = c.tempName()
			add(names[i], tuple.At(i).Type())
		}
		head = fmt.Sprintf("let (%s) = %s; ", strings.Join(names, ", "), c.value(e.Args[0], true))
	} else {
		for _, a := range e.Args {
			typ := types.Default(c.typeOf(a))
			add(paren(c.to(a, typ, true)), typ)
		}
	}
	if line {
		list = append(list, `rt.Str.of("\n")`)
	}
	return "{ " + head + "rt.print(2, rt.Str.concat_all(rt.slice_of<rt.Str>([" + strings.Join(list, ", ") + "]))) }"
}

// firstByteOf gives b for &b[0].
func firstByteOf(e ast.Expr) ast.Expr {
	if u, ok := ast.Unparen(e).(*ast.UnaryExpr); ok && u.Op == token.AND {
		if x, ok := ast.Unparen(u.X).(*ast.IndexExpr); ok {
			if lit, ok := ast.Unparen(x.Index).(*ast.BasicLit); ok && lit.Value == "0" {
				return x.X
			}
		}
	}
	return nil
}

func (c *fn) sliceLen(b, n ast.Expr) string {
	text := c.expr(b)
	if c.calls(b) {
		return paren(text) + ".sub(0, " + c.index(n) + ")"
	}
	if call, ok := ast.Unparen(n).(*ast.CallExpr); ok && builtinName(c.info(), call.Fun) == "len" && c.expr(call.Args[0]) == text {
		return text
	}
	return paren(text) + ".sub(0, " + c.index(n) + ")"
}

func (c *fn) appendCall(e *ast.CallExpr) string {
	typ := c.typeOf(e.Args[0])
	if c.isNil(e.Args[0]) {
		typ = c.typeOf(e)
	}
	elem := typ.Underlying().(*types.Slice).Elem()
	text := paren(c.to(e.Args[0], typ, true))
	if e.Ellipsis.IsValid() {
		if _, ok := c.typeOf(e.Args[1]).Underlying().(*types.Slice); !ok && !c.isNil(e.Args[1]) {
			return "rt.push_str(" + c.to(e.Args[0], typ, true) + ", " + c.expr(e.Args[1]) + ")"
		}
		if n := c.zeros(e.Args[1]); n != nil {
			return text + ".push_zeros(" + c.index(n) + ")"
		}
		return text + ".push_all(" + c.to(e.Args[1], typ, true) + ")"
	}
	if len(e.Args) > 4 { // see Slice.push3
		var rest []string
		for _, a := range e.Args[1:] {
			rest = append(rest, c.slot(a, elem))
		}
		size, _ := c.t.sizeof(elem)
		if room, ok := c.room(size * int64(len(rest))); ok { // push_all copies it
			return fmt.Sprintf("%s.push_all(rt.slice_at<%s>(%s, [%s]))", text, c.t.typ(elem), room, joinLong(rest))
		}
		return text + ".push_all(" + c.sliceOf(typ, rest, token.NoPos) + ")"
	}
	rest := make([]string, len(e.Args)-1)
	for i, a := range e.Args[1:] {
		rest[i] = c.slot(a, elem)
	}
	switch len(rest) {
	case 0:
		return text
	case 1:
		return text + ".push(" + rest[0] + ")"
	}
	return fmt.Sprintf("%s.push%d(%s)", text, len(rest), strings.Join(rest, ", "))
}

// zeros gives n for make([]T, n). Go's compiler doesn't make that slice to append it, either.
func (c *fn) zeros(e ast.Expr) ast.Expr {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || builtinName(c.info(), ast.Unparen(call.Fun)) != "make" || len(call.Args) != 2 {
		return nil
	}
	return call.Args[1]
}

func (c *fn) makeCall(e *ast.CallExpr) string {
	typ := c.typeOf(e)
	size := "0"
	if len(e.Args) > 1 {
		size = c.index(e.Args[1])
	}
	switch u := typ.Underlying().(type) {
	case *types.Slice:
		if bytes := c.constSize(e, u.Elem()); bytes >= 0 && c.staysAt(e.Lparen) {
			if room, ok := c.room(bytes); ok {
				return fmt.Sprintf("rt.Slice.make_at<%s>(%s, %s, %s)", c.t.typ(u.Elem()), room, size, c.index(e.Args[len(e.Args)-1]))
			}
		}
		most := size
		if len(e.Args) > 2 {
			most = c.index(e.Args[2])
		} else if !simple(size) {
			name := c.tempName()
			return fmt.Sprintf("{ let %s = %s; rt.Slice.make<%s>(%s, %s) }", name, size, c.t.typ(u.Elem()), name, name)
		}
		return fmt.Sprintf("rt.Slice.make<%s>(%s, %s)", c.t.typ(u.Elem()), size, most)
	case *types.Map:
		c.t.needKey(u.Key())
		return fmt.Sprintf("rt.Map.make<%s, %s>(%s)", c.t.typ(u.Key()), c.t.typ(u.Elem()), size)
	case *types.Chan:
		return fmt.Sprintf("rt.Chan.make<%s>(%s)", c.t.typ(u.Elem()), size)
	}
	panic("make " + typ.String())
}

// view says that only the operation that is written now uses e. string(b) then needs no copy of b, as in Go.
func (c *fn) view(e ast.Expr) {
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok && len(call.Args) == 1 {
		if c.views == nil {
			c.views = map[ast.Expr]bool{}
		}
		c.views[call] = true
	}
}

// convert writes T(x).
func (c *fn) convert(to types.Type, arg ast.Expr) string {
	if c.isNil(arg) || types.IsInterface(to) {
		return c.to(arg, to, true)
	}
	from := c.typeOf(arg)
	if v := c.constOf(arg); v != nil {
		if b, ok := from.Underlying().(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
			from = types.Default(from)
			if t, ok := to.Underlying().(*types.Basic); ok && t.Info()&types.IsString == 0 {
				return c.constText(v, to, true)
			}
		}
	}
	value := c.to(arg, from, true)
	src, dst := c.t.typ(from), c.t.typ(to)
	if src == dst {
		return value
	}
	fromBasic, _ := from.Underlying().(*types.Basic)
	switch t := to.Underlying().(type) {
	case *types.Basic:
		switch {
		case t.Kind() == types.UnsafePointer && fromBasic != nil: // a uintptr
			return "rt.native.pointer(" + value + ")"
		case t.Kind() == types.UnsafePointer:
			return "rt.Ptr<u8> { h: " + paren(value) + ".h }"
		case t.Info()&types.IsString != 0:
			if s, ok := from.Underlying().(*types.Slice); ok {
				if size, _ := c.t.sizeof(s.Elem()); size == 4 {
					return "rt.Str.from_runes(" + value + ")"
				}
				return "rt.Str.from_bytes(" + value + ")"
			}
			if size, _ := c.t.sizeof(from); size == 8 {
				return "rt.Str.from_rune(rt.rune_of(" + convertNumber(value, src, "u64") + "))"
			}
			return "rt.Str.from_rune(" + convertNumber(value, src, "i32") + ")"
		case fromBasic != nil && fromBasic.Kind() == types.UnsafePointer:
			return "rt.addr(" + paren(value) + ".h)"
		}
		return convertNumber(value, src, dst)
	case *types.Slice:
		if fromBasic != nil && fromBasic.Info()&types.IsString != 0 {
			if size, _ := c.t.sizeof(t.Elem()); size == 4 {
				return paren(value) + ".runes()"
			}
			return paren(value) + ".bytes()"
		}
	case *types.Array: // from a slice
		return fmt.Sprintf("rt.load<%s>(%s.prefix(%d))", dst, paren(value), t.Len())
	case *types.Pointer:
		if _, ok := from.Underlying().(*types.Slice); ok {
			return fmt.Sprintf("%s { h: rt.handle(%s.prefix(%d)) }", dst, paren(value), t.Elem().Underlying().(*types.Array).Len())
		}
		return dst + " { h: " + paren(value) + ".h }"
	case *types.Struct:
		a, b := c.t.layout(c.t.structOf(from)), c.t.layout(c.t.structOf(to))
		name := c.tempName()
		var fields []string
		for i, f := range b.fields {
			fields = append(fields, f.name+": "+c.retyped(name+"."+a.fields[i].name, a.fields[i].typ, f.typ))
		}
		return fmt.Sprintf("{ let %s = %s; %s { %s } }", name, value, dst, strings.Join(fields, ", "))
	}
	c.t.problem(arg.Pos(), "conversion from %s to %s", from, to)
	return c.t.zero(to)
}

func (c *fn) retyped(value string, from, to types.Type) string {
	if c.t.typ(from) != c.t.typ(to) {
		c.t.problem(token.NoPos, "conversion of a field from %s to %s", from, to)
	}
	return value
}

func (c *fn) slice(e *ast.SliceExpr) string {
	typ := c.typeOf(e.X)
	low := "0"
	if e.Low != nil {
		low = c.index(e.Low)
	}
	var arr *types.Array
	var x string
	if ptr, ok := typ.Underlying().(*types.Pointer); ok {
		arr = ptr.Elem().Underlying().(*types.Array)
		x = c.arraySlice(c.deref(c.value(e.X, true), ptr.Elem()), arr)
	} else if a, ok := typ.Underlying().(*types.Array); ok {
		arr = a
		x = c.arraySlice(c.place(e.X), arr)
	} else {
		x = paren(c.expr(e.X))
	}
	if e.Max != nil {
		return fmt.Sprintf("%s.sub3(%s, %s, %s)", x, low, c.index(e.High), c.index(e.Max))
	}
	if e.High == nil {
		if low == "0" {
			return x
		}
		return x + ".from(" + low + ")"
	}
	return fmt.Sprintf("%s.sub(%s, %s)", x, low, c.index(e.High))
}

func (c *fn) arraySlice(p place, arr *types.Array) string {
	return fmt.Sprintf("rt.Slice<%s> { off: %s, len: %d, cap: %d }", c.t.typ(arr.Elem()), plus(c.address(p), p.offset()), arr.Len(), arr.Len())
}

// composite writes T{...} as a value.
func (c *fn) composite(e *ast.CompositeLit, typ types.Type) string {
	switch u := typ.Underlying().(type) {
	case *types.Pointer: // &T left out inside of a slice or map
		return c.newComposite(e, u.Elem(), e.Lbrace)
	case *types.Struct:
		lit := &structLit{t: c.t, s: c.t.layout(c.t.structOf(typ))}
		for i, x := range e.Elts {
			path := []int{i}
			if kv, ok := x.(*ast.KeyValueExpr); ok {
				path, x = fieldPath(u, c.pkg.Types, kv.Key.(*ast.Ident).Name), kv.Value
			}
			in := lit
			for _, i := range path[:len(path)-1] {
				in = in.embedded(i)
			}
			f := in.s.fields[path[len(path)-1]]
			in.fields = append(in.fields, litField{f.name, c.slot(x, f.typ), nil})
		}
		return lit.String()
	case *types.Array:
		before, elems := c.elements(e, u.Elem(), u.Len())
		if before != "" {
			return "{ " + before + "[" + joinLong(elems) + "] }"
		}
		return "[" + joinLong(elems) + "]"
	case *types.Slice:
		before, elems := c.elements(e, u.Elem(), 0)
		if before != "" {
			return "{ " + before + c.sliceOf(typ, elems, e.Lbrace) + " }"
		}
		if len(elems) == 0 {
			return fmt.Sprintf("rt.Slice.make<%s>(0, 0)", c.t.typ(u.Elem()))
		}
		return c.sliceOf(typ, elems, e.Lbrace)
	case *types.Map:
		c.t.needKey(u.Key())
		name := c.tempName()
		text := fmt.Sprintf("{ let %s = rt.Map.make<%s, %s>(%d)", name, c.t.typ(u.Key()), c.t.typ(u.Elem()), len(e.Elts))
		for _, x := range e.Elts {
			kv := x.(*ast.KeyValueExpr)
			text += "\n" + c.nested(func() string {
				o := order{c: c}
				o.late = o.mapKey(kv.Key, u)
				o.values([]ast.Expr{kv.Value}, []types.Type{u.Elem()})
				c.hoistCalls(o)
				return fmt.Sprintf("%s.set(%s, %s)", name, c.slot(kv.Key, u.Key()), c.slot(kv.Value, u.Elem()))
			})
		}
		return text + "\n" + name + " }"
	}
	panic("composite " + typ.String())
}

// structLit is a struct literal. Its keys can be fields of embedded structs, which get literals too.
type structLit struct {
	t      *Translator
	s      *Struct
	fields []litField
}

type litField struct {
	name, text string
	lit        *structLit
}

func (l *structLit) embedded(i int) *structLit {
	f := l.s.fields[i]
	for _, have := range l.fields {
		if have.name == f.name {
			return have.lit
		}
	}
	in := &structLit{t: l.t, s: l.t.layout(l.t.structOf(f.typ))}
	l.fields = append(l.fields, litField{f.name, "", in})
	return in
}

func (l *structLit) String() string {
	if len(l.fields) == 0 {
		return l.s.qualified() + " {}"
	}
	var parts []string
	for _, f := range l.fields {
		if f.lit != nil {
			f.text = f.lit.String()
		}
		parts = append(parts, f.name+": "+f.text)
	}
	return l.s.qualified() + " { " + strings.Join(parts, ", ") + " }"
}

// fieldPath finds a field of a struct, or of one that is embedded in it.
func fieldPath(s *types.Struct, pkg *types.Package, name string) []int {
	obj, path, _ := types.LookupFieldOrMethod(s, false, pkg, name)
	if _, ok := obj.(*types.Var); !ok {
		panic("no field " + name)
	}
	return path
}

// elements gives the elements of a literal in the order of their indexes. If they are written in another
// order and run code, their values are computed before.
func (c *fn) elements(e *ast.CompositeLit, elem types.Type, n int64) (before string, list []string) {
	at, highest := int64(0), int64(-1)
	for _, x := range e.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			fmt.Sscan(c.constOf(kv.Key).ExactString(), &at)
		}
		if at < highest && c.calls(e) {
			before = " "
		}
		highest = max(highest, at)
		at++
	}
	at = 0
	values := map[int64]string{}
	last := n
	for _, x := range e.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			fmt.Sscan(c.constOf(kv.Key).ExactString(), &at)
			x = kv.Value
		}
		values[at] = c.slot(x, elem)
		if before != "" {
			name := c.tempName()
			before += fmt.Sprintf("let %s = %s; ", name, values[at])
			values[at] = name
		}
		at++
		last = max(last, at)
	}
	list = make([]string, last)
	for i := range list {
		if v, ok := values[int64(i)]; ok {
			list[i] = v
		} else {
			list[i] = c.t.zero(elem)
		}
	}
	return before, list
}

func (c *fn) newComposite(e *ast.CompositeLit, typ types.Type, pos token.Pos) string {
	return c.boxedAt(c.composite(e, typ), typ, c.staysAt(pos))
}
