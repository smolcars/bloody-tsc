package main

import (
	"fmt"
	"go/token"
	"go/types"
	"strings"
)

// emitPanicText writes the function that says what panic(v) prints. Like Go it asks an error for its
// message and other values for String. Numbers and booleans are printed, with their type if it has a
// name. The rest is only the name of the type.
func (t *Translator) emitPanicText() {
	text := types.NewTuple(types.NewParam(token.NoPos, nil, "", types.Typ[types.String]))
	stringer := types.NewInterfaceType([]*types.Func{
		types.NewFunc(token.NoPos, nil, "String", types.NewSignatureType(nil, nil, nil, nil, text, false)),
	}, nil).Complete()
	asks := []*types.Interface{types.Universe.Lookup("error").Type().Underlying().(*types.Interface), stringer}

	b := &strings.Builder{}
	b.WriteString("\npub fn panic_text(v: rt.Iface) -> rt.Str needs { rt.Go } {\n    match v.t {\n")
types:
	for n, typ := range t.typeList {
		if types.IsInterface(typ) {
			continue
		}
		for _, i := range asks {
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
