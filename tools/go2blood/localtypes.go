package main

import (
	"fmt"
	"go/types"
	"strings"
)

// localTypes are the instances of types declared inside of generic functions. Such a type has
// no type parameters itself, but each instance of the function has its own, also if the type doesn't use them.
// go/types knows nothing about these.
type localTypes struct {
	instances map[string]*types.Named
	keys      map[*types.Named]string             // sets the instances apart in typeKey
	origins   map[*types.Var]*types.Var           // the field in the source, for a field with another type
	generic   map[*types.Named][]*types.TypeParam // the parameters of the functions around a local type
}

func newLocalTypes() localTypes {
	return localTypes{map[string]*types.Named{}, map[*types.Named]string{}, map[*types.Var]*types.Var{}, map[*types.Named][]*types.TypeParam{}}
}

// origin gives the field as the source declares it.
func (p *Program) origin(v *types.Var) *types.Var {
	if o := p.local.origins[v]; o != nil {
		v = o
	}
	return v.Origin()
}

// applyLocal gives the instance of a type without type arguments of its own.
func (p *Program) applyLocal(s Subst, t *types.Named) types.Type {
	obj := t.Obj()
	if obj.Pkg() == nil || obj.Parent() == nil || obj.Parent() == obj.Pkg().Scope() {
		return t
	}
	params, ok := p.local.generic[t]
	if !ok {
		for scope := obj.Parent(); scope != obj.Pkg().Scope(); scope = scope.Parent() {
			for _, name := range scope.Names() {
				if param, ok := scope.Lookup(name).Type().(*types.TypeParam); ok {
					params = append(params, param)
				}
			}
		}
		p.local.generic[t] = params
	}
	if len(params) == 0 {
		return t
	}
	var args []string
	for _, param := range params {
		args = append(args, p.typeKey(p.apply(s, param)))
	}
	key := fmt.Sprintf("L%d[%s]", obj.Pos(), strings.Join(args, ","))
	if n := p.local.instances[key]; n != nil {
		return n
	}
	n := types.NewNamed(types.NewTypeName(obj.Pos(), obj.Pkg(), obj.Name(), nil), nil, nil)
	p.local.instances[key] = n
	p.local.keys[n] = key
	n.SetUnderlying(p.apply(s, t.Underlying()))
	return n
}
