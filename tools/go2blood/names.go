package main

import (
	"fmt"
	"go/types"
	"hash/fnv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Blood's keywords. Used as names they are written r#name.
var bloodKeywords = wordSet(`all as assert break buf bundle catch const continue copy default defer dyn else ensures enum
errdefer extern fail fails false fn for fork from if impl in is layer let linear loop match move mut namespace needs priv
prop provide pub quote race race_ok recur region requires return scope self service shareable simd struct test trait true
try type view where while with_timeout`)

// Method names that Blood's own traits and built-in types have too: a call must name the function in full.
var ambiguousMethods = wordSet(`hash clone eq cmp show len get set push pop next draw take replace drop add read write new`)

func wordSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(s) {
		set[w] = true
	}
	return set
}

func escape(name string) string {
	if name == "main" {
		return "main_" // Blood takes x.main for the start of a program, which nothing may call
	}
	if bloodKeywords[name] {
		return "r#" + name
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r > 127 }) {
		var b strings.Builder
		for _, r := range name {
			if r > 127 {
				fmt.Fprintf(&b, "u%x", r)
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	return name
}

// typeName is the Blood name of a struct type. It starts with a capital letter: Blood does not find the
// methods of a type of another namespace whose name starts with a small one.
func typeName(obj *types.TypeName) string {
	name := obj.Name()
	r, n := utf8.DecodeRuneInString(name)
	if unicode.IsUpper(r) {
		return escape(name)
	}
	want := string(unicode.ToUpper(r)) + name[n:]
	if r == '_' {
		want = "T" + name
	}
	if obj.Pkg().Scope().Lookup(want) != nil {
		want += "_"
	}
	return escape(want)
}

// namespace of a Go package: internal/ls/lsutil is ls.lsutil. Go's library starts
// with "go.", and its internal packages with "go.int.".
func namespace(path string) string {
	if isModule(path) {
		path = strings.TrimPrefix(strings.TrimPrefix(path, modulePath), "/")
		path = strings.TrimPrefix(path, "internal/")
	} else {
		if rest, ok := strings.CutPrefix(path, "internal/"); ok {
			path = "int/" + rest // strconv and internal/strconv are two packages
		}
		path = "go/" + path
	}
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = escape(strings.Map(func(r rune) rune {
			if r == '-' || r == '.' {
				return '_'
			}
			return r
		}, p))
	}
	return strings.Join(parts, ".")
}

// names gives each key one unique name inside of a namespace.
type names struct {
	byKey  map[string]string
	byName map[string]string
}

func newNames() *names { return &names{map[string]string{}, map[string]string{}} }

func (n *names) get(ns, want, key string) string {
	if got, ok := n.byKey[key]; ok {
		return got
	}
	name := want
	for i := 2; n.byName[ns+"."+name] != ""; i++ {
		name = fmt.Sprintf("%s_%d", want, i)
	}
	n.byName[ns+"."+name] = key
	n.byKey[key] = name
	return name
}

// short is a readable part of a name for a type: "NodePtr", "Slice_Str", "Func".
func (t *Translator) short(typ types.Type) string {
	switch u := types.Unalias(typ).(type) {
	case *types.Named:
		if _, ok := u.Underlying().(*types.Struct); ok {
			return t.structOf(u).name
		}
		name := u.Obj().Name()
		for a := range u.TypeArgs().Types() {
			name += "_" + t.short(a)
		}
		return name
	case *types.Basic:
		if u.Kind() == types.String || u.Kind() == types.UntypedString {
			return "Str"
		}
		return u.Name()
	case *types.Pointer:
		if s := t.structOf(u.Elem()); s != nil {
			return s.name + "Ptr"
		}
		return "Ptr_" + t.short(u.Elem())
	case *types.Slice:
		return "Slice_" + t.short(u.Elem())
	case *types.Array:
		return fmt.Sprintf("Arr%d_%s", u.Len(), t.short(u.Elem()))
	case *types.Map:
		return "Map_" + t.short(u.Key()) + "_" + t.short(u.Elem())
	case *types.Chan:
		return "Chan_" + t.short(u.Elem())
	case *types.Struct:
		return t.structOf(u).name
	case *types.Interface:
		return "Iface"
	case *types.Signature:
		return "Func"
	case *types.Tuple:
		var parts []string
		for v := range u.Variables() {
			parts = append(parts, t.short(v.Type()))
		}
		return strings.Join(parts, "_")
	}
	panic(fmt.Sprintf("short: %T", typ))
}

// clip keeps generated names readable: long ones end with a hash.
func clip(name string) string { return clipTo(name, 72) }

func clipTo(name string, most int) string {
	if len(name) <= most {
		return name
	}
	h := fnv.New32a()
	h.Write([]byte(name))
	return fmt.Sprintf("%s_%08x", name[:most-9], h.Sum32())
}
