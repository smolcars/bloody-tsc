// Package unique keeps one copy of each value. Go's also forgets values that nobody uses.
package unique

import "sync"

type Handle[T comparable] struct{ value *T }

func (h Handle[T]) Value() T { return *h.value }

// A value can be there for more than one type: int(1) for int and for any. None is a nil *T.
type key struct{ none, value any }

var (
	lock sync.Mutex
	all  = map[key]any{}
)

func Make[T comparable](value T) Handle[T] {
	lock.Lock()
	defer lock.Unlock()
	k := key{(*T)(nil), value}
	if p, ok := all[k]; ok {
		return Handle[T]{p.(*T)}
	}
	p := new(T)
	*p = value
	all[k] = p
	return Handle[T]{p}
}
