// Package unique keeps one copy of each value. Go's also forgets values that nobody uses.
package unique

import "sync"

type Handle[T comparable] struct{ value *T }

func (h Handle[T]) Value() T { return *h.value }

var (
	lock sync.Mutex
	all  = map[any]any{}
)

func Make[T comparable](value T) Handle[T] {
	lock.Lock()
	defer lock.Unlock()
	if p, ok := all[value]; ok {
		return Handle[T]{p.(*T)}
	}
	p := new(T)
	*p = value
	all[value] = p
	return Handle[T]{p}
}
