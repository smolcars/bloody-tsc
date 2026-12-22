package main

import (
	"fmt"
	"go/types"
	"strings"
)

// Subst maps the type parameters of a generic function or type to the types of one instance.
type Subst map[*types.TypeParam]types.Type

// apply replaces type parameters in t. It returns t itself when nothing changes.
func (p *Program) apply(s Subst, t types.Type) types.Type {
	if len(s) == 0 || t == nil {
		return t
	}
	switch t := t.(type) {
	case *types.Basic:
		return t
	case *types.TypeParam:
		if r, ok := s[t]; ok {
			return r
		}
		return t
	case *types.Alias:
		return p.apply(s, types.Unalias(t))
	case *types.Pointer:
		if e := p.apply(s, t.Elem()); e != t.Elem() {
			return types.NewPointer(e)
		}
	case *types.Slice:
		if e := p.apply(s, t.Elem()); e != t.Elem() {
			return types.NewSlice(e)
		}
	case *types.Array:
		if e := p.apply(s, t.Elem()); e != t.Elem() {
			return types.NewArray(e, t.Len())
		}
	case *types.Chan:
		if e := p.apply(s, t.Elem()); e != t.Elem() {
			return types.NewChan(t.Dir(), e)
		}
	case *types.Map:
		k, e := p.apply(s, t.Key()), p.apply(s, t.Elem())
		if k != t.Key() || e != t.Elem() {
			return types.NewMap(k, e)
		}
	case *types.Named:
		args := t.TypeArgs()
		if args.Len() == 0 {
			return p.applyLocal(s, t)
		}
		changed := false
		next := make([]types.Type, args.Len())
		for i := range next {
			next[i] = p.apply(s, args.At(i))
			changed = changed || next[i] != args.At(i)
		}
		if changed {
			r, err := types.Instantiate(p.ctx, t.Origin(), next, false)
			if err != nil {
				panic(err)
			}
			return r
		}
	case *types.Tuple:
		if vars, changed := p.applyVars(s, t.Len(), t.At); changed {
			return types.NewTuple(vars...)
		}
	case *types.Struct:
		if vars, changed := p.applyVars(s, t.NumFields(), t.Field); changed {
			tags := make([]string, len(vars))
			for i := range tags {
				tags[i] = t.Tag(i)
			}
			return types.NewStruct(vars, tags)
		}
	case *types.Signature:
		params, c1 := p.applyVars(s, t.Params().Len(), t.Params().At)
		results, c2 := p.applyVars(s, t.Results().Len(), t.Results().At)
		if c1 || c2 {
			return types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), types.NewTuple(results...), t.Variadic())
		}
	case *types.Interface:
		changed := false
		var methods []*types.Func
		for m := range t.ExplicitMethods() {
			sig := p.apply(s, m.Type()).(*types.Signature)
			if sig != m.Type() {
				changed = true
				m = types.NewFunc(m.Pos(), m.Pkg(), m.Name(), sig)
			}
			methods = append(methods, m)
		}
		var embedded []types.Type
		for e := range t.EmbeddedTypes() {
			r := p.apply(s, e)
			changed = changed || r != e
			embedded = append(embedded, r)
		}
		if changed {
			return types.NewInterfaceType(methods, embedded).Complete()
		}
	case *types.Union:
	default:
		panic(fmt.Sprintf("apply: %T", t))
	}
	return t
}

func (p *Program) applyVars(s Subst, n int, at func(int) *types.Var) ([]*types.Var, bool) {
	vars := make([]*types.Var, n)
	changed := false
	for i := range vars {
		v := at(i)
		if r := p.apply(s, v.Type()); r != v.Type() {
			changed = true
			if v.IsField() {
				field := types.NewField(v.Pos(), v.Pkg(), v.Name(), r, v.Embedded())
				p.local.origins[field] = p.origin(v)
				v = field
			} else {
				v = types.NewParam(v.Pos(), v.Pkg(), v.Name(), r)
			}
		}
		vars[i] = v
	}
	return vars, changed
}

// typeKey is a text that is equal for identical types only. Types declared inside of functions get
// their position, because two functions may use one name.
func (p *Program) typeKey(t types.Type) string {
	var b strings.Builder
	p.writeKey(&b, t)
	return b.String()
}

func (p *Program) writeKey(b *strings.Builder, t types.Type) {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		obj := t.Obj()
		if key := p.local.keys[t]; key != "" {
			b.WriteString(key)
		}
		if obj.Pkg() != nil {
			b.WriteString(strings.TrimPrefix(obj.Pkg().Path(), modulePath+"/internal/"))
			b.WriteByte('.')
			if obj.Parent() != obj.Pkg().Scope() && obj.Parent() != nil {
				pos := p.Fset.Position(obj.Pos())
				fmt.Fprintf(b, "L%d_%d.", pos.Line, pos.Column)
			}
		}
		b.WriteString(obj.Name())
		if n := t.TypeArgs().Len(); n > 0 {
			b.WriteByte('[')
			for i := range n {
				if i > 0 {
					b.WriteByte(',')
				}
				p.writeKey(b, t.TypeArgs().At(i))
			}
			b.WriteByte(']')
		}
	case *types.Pointer:
		b.WriteByte('*')
		p.writeKey(b, t.Elem())
	case *types.Slice:
		b.WriteString("[]")
		p.writeKey(b, t.Elem())
	case *types.Array:
		fmt.Fprintf(b, "[%d]", t.Len())
		p.writeKey(b, t.Elem())
	case *types.Chan:
		b.WriteString([]string{"chan(", "chan<-(", "<-chan("}[t.Dir()])
		p.writeKey(b, t.Elem())
		b.WriteByte(')')
	case *types.Map:
		b.WriteString("map[")
		p.writeKey(b, t.Key())
		b.WriteByte(']')
		p.writeKey(b, t.Elem())
	case *types.Tuple:
		b.WriteByte('(')
		for i := range t.Len() {
			if i > 0 {
				b.WriteByte(',')
			}
			p.writeKey(b, t.At(i).Type())
		}
		b.WriteByte(')')
	case *types.Signature:
		b.WriteString("func")
		p.writeKey(b, t.Params())
		if t.Variadic() {
			b.WriteString("...")
		}
		p.writeKey(b, t.Results())
	case *types.Struct:
		b.WriteString("struct{")
		for i := range t.NumFields() {
			f := t.Field(i)
			b.WriteString(f.Name())
			b.WriteByte(' ')
			p.writeKey(b, f.Type())
			if f.Embedded() {
				b.WriteString(" embedded")
			}
			if t.Tag(i) != "" {
				fmt.Fprintf(b, " %q", t.Tag(i))
			}
			b.WriteByte(';')
		}
		b.WriteByte('}')
	case *types.Interface:
		if t.NumMethods() == 0 {
			b.WriteString("any")
			return
		}
		b.WriteString("interface{")
		for i := range t.NumMethods() {
			m := t.Method(i)
			b.WriteString(m.Name())
			p.writeKey(b, m.Type())
			b.WriteByte(';')
		}
		b.WriteByte('}')
	case *types.TypeParam:
		fmt.Fprintf(b, "$%s", t.Obj().Name())
	case *types.Basic:
		b.WriteString(types.Typ[t.Kind()].Name()) // byte is uint8
	default:
		b.WriteString(types.TypeString(t, nil))
	}
}
