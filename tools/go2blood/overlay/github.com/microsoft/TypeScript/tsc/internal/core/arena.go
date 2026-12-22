package core

// Arena allocates values of one type. In Go it saves work of the garbage collector. The runtime of the
// port already allocates by moving a pointer, so there is nothing to save.
type Arena[T any] struct{}

func (a *Arena[T]) New() *T { return new(T) }

func (a *Arena[T]) NewSlice(size int) []T {
	if size == 0 {
		return nil
	}
	return make([]T, size)
}

func (a *Arena[T]) NewSlice1(t T) []T { return []T{t} }

func (a *Arena[T]) Clone(t []T) []T {
	if len(t) == 0 {
		return nil
	}
	slice := make([]T, len(t))
	copy(slice, t)
	return slice
}
