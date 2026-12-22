package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
)

// Complex numbers: the compiler has none, but package fmt can print them. Both sizes are a pair of
// f64 in Blood. Only what fmt and reflect do with them is here, not arithmetic.
const complexType = "rt.native.Complex"

func isComplex(typ types.Type) bool {
	b, ok := typ.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsComplex != 0
}

func (c *fn) complexBuiltin(name string, e *ast.CallExpr) string {
	if name == "complex" {
		f := types.Typ[types.Float64]
		part := func(e ast.Expr) string {
			if c.constOf(e) != nil {
				return c.to(e, f, true)
			}
			return convertNumber(c.expr(e), c.t.typ(c.typeOf(e)), "f64")
		}
		return fmt.Sprintf("%s { re: %s, im: %s }", complexType, part(e.Args[0]), part(e.Args[1]))
	}
	field := ".re"
	if name == "imag" {
		field = ".im"
	}
	return convertNumber(paren(c.expr(e.Args[0]))+field, "f64", c.t.typ(c.typeOf(e)))
}

func (c *fn) complexConst(v constant.Value) string {
	f := types.Typ[types.Float64]
	return fmt.Sprintf("%s { re: %s, im: %s }", complexType, c.constText(constant.Real(v), f, false), c.constText(constant.Imag(v), f, false))
}
