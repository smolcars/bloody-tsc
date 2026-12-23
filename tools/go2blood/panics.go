package main

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"
)

// panicAsks are the interfaces that say what panic(v) prints: error and fmt.Stringer.
var panicAsks = []*types.Interface{
	types.Universe.Lookup("error").Type().Underlying().(*types.Interface),
	types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, "String", types.NewSignatureType(nil, nil, nil, nil,
		types.NewTuple(types.NewParam(token.NoPos, nil, "", types.Typ[types.String])), false))}, nil).Complete(),
}

// panics reaches the methods that a panic with a value of this type can call.
func (r *Reach) panics(typ types.Type) {
	if mayBeNil(typ) {
		r.typ(r.prog.nilError())
	}
	for _, i := range panicAsks {
		if types.IsInterface(typ) || types.Implements(typ, i) {
			r.ifaceMethod(i, i.Method(0))
		}
	}
}

// emitPanicText writes the function that says what panic(v) prints. Like Go it asks an error for its
// message and other values for String. Numbers and booleans are printed, with their type if it has a
// name. The rest is only the name of the type.
func (t *Translator) emitPanicText() {
	b := &strings.Builder{}
	id := t.sigOf(types.NewSignatureType(nil, nil, nil, nil, nil, false)).target("gen.panic_ask(f.env())")
	fmt.Fprintf(b, "\n/// panic(v)\n@inline(always)\npub fn panic_value(v: rt.Iface) needs { rt.Go } {\n    value_panics(v)\n    rt.never()\n}\n@cold\nfn value_panics(v: rt.Iface) needs { rt.Go } { rt.panic_asking(v, %d) }\n", id)
	b.WriteString("pub fn panic_ask(p: u32) needs { rt.Go } { rt.panic_says(p, panic_text(rt.panic_of(p))) }\n")
	b.WriteString("\npub fn panic_text(v: rt.Iface) -> rt.Str needs { rt.Go } {\n    match v.t {\n")
types:
	for n, typ := range t.typeList {
		if types.IsInterface(typ) {
			continue
		}
		for _, i := range panicAsks {
			if m := i.Method(0); types.Implements(typ, i) && t.calls(typ, m) {
				fmt.Fprintf(b, "        %d => gen.%s(v)\n", n+1, t.dispatch(i, m, m.Signature()).name)
				continue types
			}
		}
		u, ok := typ.Underlying().(*types.Basic)
		if !ok || u.Info()&(types.IsInteger|types.IsBoolean|types.IsString) == 0 {
			continue
		}
		value := t.fromIface(typ, "v")
		if u.Info()&types.IsString == 0 {
			value = "rt.Str.of(\"${" + value + "}\")"
		}
		if _, named := typ.(*types.Named); named {
			quote := ""
			if u.Info()&types.IsString != 0 {
				quote = `\"`
			}
			value = fmt.Sprintf("rt.Str.concat3(rt.Str.of(\"%s(%s\"), %s, rt.Str.of(\"%s)\"))", typeString(typ), quote, value, quote)
		}
		fmt.Fprintf(b, "        %d => %s\n", n+1, value)
	}
	b.WriteString("        _ => type_name(v.t)\n    }\n}\n")
	t.file("gen", "panic").body.WriteString(b.String())
}
