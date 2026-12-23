package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// paren wraps a text in parentheses unless it is one operand already.
func paren(s string) string {
	depth := 0
	for i, r := range s {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ' ':
			if depth == 0 {
				return "(" + s + ")"
			}
		case '-', '!', '~':
			if i == 0 {
				return "(" + s + ")"
			}
		}
	}
	if strings.HasPrefix(s, "{") {
		return "(" + s + ")"
	}
	return s
}

func convertNumber(value, from, to string) string {
	if from == to {
		return value
	}
	return paren(value) + ".to_" + to + "()"
}

func (c *fn) typeOf(e ast.Expr) types.Type {
	e = ast.Unparen(e)
	if tv, ok := c.info().Types[e]; ok && tv.Type != nil {
		return c.t.prog.apply(c.subst, tv.Type)
	}
	if id, ok := e.(*ast.Ident); ok {
		if obj := c.info().ObjectOf(id); obj != nil {
			return c.t.prog.apply(c.subst, obj.Type())
		}
	}
	panic(fmt.Sprintf("%s: no type for %T", c.t.prog.Fset.Position(e.Pos()), e))
}

func (c *fn) constOf(e ast.Expr) constant.Value { return c.info().Types[e].Value }

func (c *fn) isNil(e ast.Expr) bool { return c.info().Types[ast.Unparen(e)].IsNil() }

// constText writes a constant. With a suffix it needs no context to have its type.
func (c *fn) constText(v constant.Value, typ types.Type, suffix bool) string {
	b, ok := typ.Underlying().(*types.Basic)
	if !ok { // a constant stored in an interface
		b = types.Default(types.Typ[types.UntypedNil]).(*types.Basic)
	}
	name := c.t.typ(typ)
	switch {
	case b.Info()&types.IsBoolean != 0:
		return strconv.FormatBool(constant.BoolVal(v))
	case b.Info()&types.IsString != 0:
		return c.t.literal(constant.StringVal(v))
	case b.Info()&types.IsInteger != 0:
		text := constant.ToInt(v).ExactString()
		if suffix {
			text += name
		}
		return text
	case b.Info()&types.IsFloat != 0:
		f, _ := constant.Float64Val(constant.ToFloat(v))
		if name == "f32" {
			f32, _ := constant.Float32Val(constant.ToFloat(v))
			f = float64(f32)
		}
		var text string
		if f == math.Trunc(f) && math.Abs(f) < 1e300 {
			text = new(big.Float).SetFloat64(f).Text('f', 1)
		} else {
			text = strconv.FormatFloat(f, 'e', -1, 64)
			if !strings.ContainsAny(text[:strings.IndexByte(text, 'e')], ".") {
				text = strings.Replace(text, "e", ".0e", 1)
			}
			text = strings.Replace(text, "e+", "e", 1)
		}
		if suffix {
			text += name
		}
		return text
	case b.Info()&types.IsComplex != 0:
		return c.complexConst(v)
	}
	panic(fmt.Sprintf("constText: %s", typ))
}

// constRef names a package constant when the expression is one and keeps its type.
func (c *fn) constRef(e ast.Expr, typ types.Type) (string, bool) {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return "", false
	}
	k, ok := c.info().Uses[id].(*types.Const)
	if !ok || k.Pkg() == nil || k.Parent() != k.Pkg().Scope() {
		return "", false
	}
	own, isBasic := k.Type().Underlying().(*types.Basic)
	if !isBasic || own.Info()&types.IsNumeric == 0 || own.Info()&types.IsUntyped != 0 {
		return "", false
	}
	if c.t.typ(k.Type()) != c.t.typ(typ) {
		return "", false
	}
	return c.t.constant(k), true
}

// expr writes an expression whose type must be clear without context.
func (c *fn) expr(e ast.Expr) string { return c.value(e, true) }

// slot writes an expression for a place whose type Blood knows: numbers need no suffix.
func (c *fn) slot(e ast.Expr, target types.Type) string { return c.to(e, target, false) }

// to writes an expression converted to the type of the place it goes to.
func (c *fn) to(e ast.Expr, target types.Type, suffix bool) string {
	if c.isNil(e) {
		return c.t.zero(target)
	}
	from := c.typeOf(e)
	if types.IsInterface(target) && !types.IsInterface(from) {
		if v := c.constOf(e); v != nil {
			from = types.Default(from)
			return c.t.toIface(from, c.constText(v, from, true))
		}
		return c.t.toIface(from, c.value(e, true))
	}
	if v := c.constOf(e); v != nil {
		if ref, ok := c.constRef(e, target); ok {
			return ref
		}
		return c.constText(v, target, suffix)
	}
	return c.value(e, suffix)
}

// converted changes a value that is already written to another type, as an assignment does.
func (c *fn) converted(value string, from, target types.Type) string {
	if types.IsInterface(target) && !types.IsInterface(from) {
		return c.t.toIface(from, value)
	}
	return value
}

func (c *fn) value(e ast.Expr, suffix bool) string {
	e = ast.Unparen(e)
	if text, ok := c.hoisted[e]; ok {
		return text
	}
	tv := c.info().Types[e]
	if tv.Value != nil {
		typ := c.typeOf(e)
		if ref, ok := c.constRef(e, typ); ok {
			return ref
		}
		return c.constText(tv.Value, types.Default(typ), suffix)
	}
	switch e := e.(type) {
	case *ast.Ident:
		return c.ident(e)
	case *ast.BasicLit:
		panic("a literal without a value")
	case *ast.CompositeLit:
		return c.composite(e, c.typeOf(e))
	case *ast.FuncLit:
		return c.funcLit(e)
	case *ast.CallExpr:
		return c.call(e)
	case *ast.SelectorExpr:
		sel := c.info().Selections[e]
		if sel == nil {
			return c.ident(e.Sel)
		}
		switch sel.Kind() {
		case types.FieldVal:
			return c.load(c.place(e))
		case types.MethodVal:
			return c.methodValue(e)
		}
		return c.methodExpr(e)
	case *ast.IndexExpr:
		if _, ok := c.typeOf(e.X).Underlying().(*types.Signature); ok {
			return c.funcValue(e)
		}
		c.view(e.Index)
		return c.load(c.place(e))
	case *ast.IndexListExpr:
		return c.funcValue(e)
	case *ast.StarExpr:
		return c.load(c.place(e))
	case *ast.SliceExpr:
		return c.slice(e)
	case *ast.UnaryExpr:
		return c.unary(e)
	case *ast.BinaryExpr:
		return c.binary(e)
	case *ast.TypeAssertExpr:
		return c.typeAssert(e)
	}
	panic(fmt.Sprintf("%s: value of %T", c.t.prog.Fset.Position(e.Pos()), e))
}

func (c *fn) ident(id *ast.Ident) string {
	switch obj := c.info().ObjectOf(id).(type) {
	case *types.Var:
		if v, n := c.knownFunc(id); n != 0 {
			return fmt.Sprintf("rt.Func.of(%d, %s.env())", n, c.load(c.varPlace(v)))
		}
		return c.load(c.varPlace(obj))
	case *types.Func:
		return c.funcValue(id)
	case *types.Nil:
		panic("nil without a target")
	default:
		panic(fmt.Sprintf("%s: ident %s is %T", c.t.prog.Fset.Position(id.Pos()), id.Name, obj))
	}
}

func (c *fn) unary(e *ast.UnaryExpr) string {
	switch e.Op {
	case token.AND:
		x := ast.Unparen(e.X)
		if lit, ok := x.(*ast.CompositeLit); ok {
			return c.newComposite(lit, c.typeOf(lit), e.Pos())
		}
		return c.addressOf(c.place(x), e.Pos())
	case token.NOT:
		return "!" + paren(c.expr(e.X))
	case token.SUB:
		if b := c.typeOf(e.X).Underlying().(*types.Basic); b.Info()&types.IsUnsigned != 0 {
			return c.t.zero(b) + " - " + paren(c.expr(e.X))
		}
		return "-" + paren(c.expr(e.X))
	case token.ADD:
		return c.expr(e.X)
	case token.XOR:
		return "~" + paren(c.expr(e.X))
	case token.ARROW:
		return paren(c.expr(e.X)) + ".receive()"
	}
	panic("unary " + e.Op.String())
}

func (c *fn) binary(e *ast.BinaryExpr) string {
	switch e.Op {
	case token.LAND, token.LOR:
		right := c.nested(func() string { c.sequence(e.Y); return c.logic(e.Y, e.Op) })
		return c.logic(e.X, e.Op) + " " + e.Op.String() + " " + right
	case token.EQL, token.NEQ:
		return c.equal(e)
	case token.SHL, token.SHR:
		return c.shift(e.Op, c.expr(e.X), c.typeOf(e.X), e.Y)
	}
	typ := c.typeOf(e.X)
	if c.constOf(e.X) != nil {
		typ = c.typeOf(e.Y)
	}
	if b, ok := typ.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		if e.Op == token.ADD {
			var parts []string
			c.concatParts(e, &parts)
			text := paren(parts[0])
			for _, p := range parts[1:] {
				text += ".concat(" + p + ")"
			}
			return text
		}
		c.view(e.X)
		c.view(e.Y)
		return "rt.Str.cmp(" + c.expr(e.X) + ", " + c.expr(e.Y) + ") " + e.Op.String() + " 0"
	}
	// A constant takes the type of the other side.
	x, y := c.to(e.X, typ, true), c.to(e.Y, typ, c.constOf(e.X) != nil)
	return c.arithTyped(e.Op, x, y, typ)
}

func (c *fn) isInteger(typ types.Type) bool {
	b, ok := typ.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

// positiveNumber matches a constant that is safe to divide by.
var positiveNumber = regexp.MustCompile(`^[1-9][0-9a-fx_]*([iu]\d+)?$`)

// arithTyped is arith, with Go's rules for the division of integers by a variable.
func (c *fn) arithTyped(op token.Token, x, y string, typ types.Type) string {
	if (op == token.QUO || op == token.REM) && c.isInteger(typ) && !positiveNumber.MatchString(y) {
		name := "rt.div"
		if op == token.REM {
			name = "rt.rem"
		}
		return fmt.Sprintf("%s<%s>(%s, %s)", name, c.t.typ(typ), x, y)
	}
	return c.arith(op, x, y)
}

func (c *fn) arith(op token.Token, x, y string) string {
	if op == token.AND_NOT {
		return paren(x) + " & ~" + paren(y)
	}
	return paren(x) + " " + op.String() + " " + paren(y)
}

func (c *fn) logic(e ast.Expr, op token.Token) string {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && c.constOf(e) == nil && c.hoisted[b] == "" {
		if b.Op == op {
			return c.binary(b)
		}
		if b.Op == token.EQL || b.Op == token.NEQ || b.Op == token.LSS || b.Op == token.GTR || b.Op == token.LEQ || b.Op == token.GEQ {
			return c.binary(b)
		}
	}
	return paren(c.expr(e))
}

func (c *fn) concatParts(e ast.Expr, parts *[]string) {
	if b, ok := ast.Unparen(e).(*ast.BinaryExpr); ok && b.Op == token.ADD && c.constOf(e) == nil {
		c.concatParts(b.X, parts)
		c.concatParts(b.Y, parts)
		return
	}
	*parts = append(*parts, c.expr(e))
}

// shift writes x << y. Go gives 0 (or the sign) when the count is too large, Blood does not.
func (c *fn) shift(op token.Token, x string, typ types.Type, y ast.Expr) string {
	name := c.t.typ(typ)
	if v := c.constOf(y); v != nil {
		n, exact := constant.Int64Val(constant.ToInt(v))
		size, _ := c.t.sizeof(typ)
		if exact && n < size*8 {
			return paren(x) + " " + op.String() + " " + strconv.FormatInt(n, 10)
		}
	}
	fn := "rt.shl"
	if op == token.SHR {
		fn = "rt.shr"
	}
	from := c.t.typ(c.typeOf(y))
	if c.constOf(y) == nil && strings.HasPrefix(from, "i") {
		return fmt.Sprintf("%s<%s>(%s, rt.shift_count(%s))", fn, name, x, convertNumber(c.expr(y), from, "i64"))
	}
	return fmt.Sprintf("%s<%s>(%s, %s)", fn, name, x, convertNumber(c.expr(y), from, "u64"))
}

func (c *fn) equal(e *ast.BinaryExpr) string {
	not := e.Op == token.NEQ
	x, y := e.X, e.Y
	c.view(x)
	c.view(y)
	if c.isNil(x) {
		x, y = y, x
	}
	if c.isNil(y) {
		text := paren(c.expr(x)) + ".is_nil()"
		if not {
			return "!" + text
		}
		return text
	}
	if a, ok := c.elementAddr(x); ok {
		if b, ok := c.elementAddr(y); ok {
			return a + " " + e.Op.String() + " " + b
		}
	}
	tx, ty := c.typeOf(x), c.typeOf(y)
	typ := tx
	if types.IsInterface(ty) || c.constOf(x) != nil && !types.IsInterface(tx) {
		typ = ty
	}
	return c.compare(c.to(x, typ, true), c.to(y, typ, c.constOf(x) != nil), typ, not)
}

// elementAddr gives the address that &s[i] is, to compare it. Not every element can have a handle.
func (c *fn) elementAddr(e ast.Expr) (string, bool) {
	e = ast.Unparen(e)
	u, ok := e.(*ast.UnaryExpr)
	if !ok || u.Op != token.AND || c.hoisted[e] != "" {
		return "", false
	}
	i, ok := ast.Unparen(u.X).(*ast.IndexExpr)
	if !ok {
		return "", false
	}
	if _, ok := c.typeOf(i.X).Underlying().(*types.Slice); !ok {
		return "", false
	}
	p := c.place(i)
	return fmt.Sprintf("%s.addr(%s)", paren(p.text), p.index), true
}

func (c *fn) compare(x, y string, typ types.Type, not bool) string {
	switch typ.Underlying().(type) {
	case *types.Interface:
		text := "rt.iface_eq(" + x + ", " + y + ")"
		if not {
			return "!" + text
		}
		return text
	case *types.Struct:
		s := c.t.structOf(typ)
		c.t.needEquality(s)
		text := fmt.Sprintf("%s.same(%s, %s)", s.qualified(), x, y)
		if not {
			return "!" + text
		}
		return text
	case *types.Array:
		elem := typ.Underlying().(*types.Array).Elem()
		if b, ok := elem.Underlying().(*types.Basic); ok && b.Info()&(types.IsInteger|types.IsBoolean) != 0 {
			break
		}
		if typ.Underlying().(*types.Array).Len() == 0 {
			return fmt.Sprintf("{ let _ = %s; let _ = %s; %t }", x, y, !not)
		}
		text := fmt.Sprintf("{ let x_ = %s; let y_ = %s; let same_ = true; for i_ in 0..x_.len() { if %s { same_ = false; break } }; same_ }",
			x, y, c.compare("x_[i_]", "y_[i_]", elem, true))
		if not {
			return "!(" + text + ")"
		}
		return text
	}
	if b, ok := typ.Underlying().(*types.Basic); ok && b.Info()&types.IsString != 0 {
		text := "rt.Str.eq(" + x + ", " + y + ")"
		if not {
			return "!" + text
		}
		return text
	}
	if isComplex(typ) {
		text := fmt.Sprintf("({ let x_ = %s; let y_ = %s; x_.re == y_.re && x_.im == y_.im })", x, y)
		if not {
			return "!" + text
		}
		return text
	}
	op := " == "
	if not {
		op = " != "
	}
	return paren(x) + op + paren(y)
}

func (t *Translator) needEquality(s *Struct) {
	if s.needEq {
		return
	}
	s.needEq = true
	for i := range s.typ.NumFields() {
		if f := t.structOf(s.typ.Field(i).Type()); f != nil {
			t.needEquality(f)
		}
	}
}

func (c *fn) typeAssert(e *ast.TypeAssertExpr) string {
	target := c.typeOf(e)
	if tuple, ok := target.(*types.Tuple); ok {
		return c.typeAssert2(e, tuple.At(0).Type())
	}
	x := c.expr(e.X)
	if types.IsInterface(target) {
		name := c.tempName()
		return fmt.Sprintf("{ let %s = %s; if !%s { gen.bad_iface(%s.t, %q) }; %s }", name, x, c.typeTest(name, target), name, typeString(target), name)
	}
	return c.t.fromIface(target, fmt.Sprintf("gen.expect(%s, %d)", x, c.t.typeID(target)))
}

func (c *fn) typeAssert2(e *ast.TypeAssertExpr, target types.Type) string {
	x, let := c.expr(e.X), ""
	if !simple(x) {
		name := c.tempName()
		let = "let " + name + " = " + x + "; "
		x = name
	}
	return fmt.Sprintf("{ %sif %s { (%s, true) } else { (%s, false) } }", let, c.typeTest(x, target), c.assertValue(x, target), c.t.zero(target))
}

func (c *fn) assertValue(x string, target types.Type) string {
	if types.IsInterface(target) {
		return x
	}
	return c.t.fromIface(target, x)
}

// typeTest asks if an interface holds a type, or something that implements an interface.
func (c *fn) typeTest(x string, target types.Type) string {
	if i, ok := target.Underlying().(*types.Interface); ok {
		if i.NumMethods() == 0 {
			return "!" + x + ".is_nil()"
		}
		return "gen." + c.t.implementsTest(i) + "(" + x + ".t)"
	}
	return fmt.Sprintf("%s.t == %d", x, c.t.typeID(target))
}

func (c *fn) tempName() string {
	c.top.temps++
	return fmt.Sprintf("t%d_", c.top.temps)
}
