package main

import (
	"fmt"
	"go/types"
	"strings"
)

// localTypes are the instances of types declared inside of generic functions. Such a type can use the
// type parameters of the function without having any itself, so go/types knows nothing about instances.
type localTypes struct {
	instances map[string]*types.Named
	keys      map[*types.Named]string             // sets the instances apart in typeKey
	origins   map[*types.Var]*types.Var           // the field in the source, for a field with another type
	generic   map[*types.Named][]*types.TypeParam // the parameters that a local type mentions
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
		seen := map[types.Type]bool{}
		mentioned(t, seen)
		for typ := range seen {
			if param, ok := typ.(*types.TypeParam); ok {
				params = append(params, param)
			}
		}
		sortParams(params)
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

// mentioned collects t and all types in it.
func mentioned(t types.Type, seen map[types.Type]bool) {
	t = types.Unalias(t)
	if seen[t] {
		return
	}
	seen[t] = true
	if n, ok := t.(*types.Named); ok {
		for a := range n.TypeArgs().Types() {
			mentioned(a, seen)
		}
		if n.TypeArgs().Len() > 0 || n.Obj().Pkg() == nil || n.Obj().Parent() == n.Obj().Pkg().Scope() {
			return
		}
	}
	if _, ok := t.(*types.TypeParam); ok {
		return
	}
	for _, p := range parts(t) {
		mentioned(p, seen)
	}
}

func sortParams(list []*types.TypeParam) {
	for i := range list {
		for j := i; j > 0 && list[j].Obj().Pos() < list[j-1].Obj().Pos(); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}
