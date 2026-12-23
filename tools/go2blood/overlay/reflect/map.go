package reflect

func MakeMap(t Type) Value { return MakeMapWithSize(t, 0) }

func MakeMapWithSize(t Type, n int) Value {
	if t.Kind() != Map {
		panic("reflect.MakeMapWithSize of non-map type")
	}
	r := t.common()
	size, _ := r.entry()
	return Value{typ: r, flag: flagWord, at: uintptr(mapMake(size, n))}
}

// entry returns the size of an entry of a map type, and where its value begins: see Entry in rt/map.blood.
func (t *rtype) entry() (size, value uintptr) {
	value = roundUp(t.key.size, uintptr(t.elem.align))
	return roundUp(value+t.elem.size, uintptr(max(t.key.align, t.elem.align))), value
}

func roundUp(n, align uintptr) uintptr { return (n + align - 1) &^ (align - 1) }

// copyAt copies something out of a map, where it doesn't stay.
func copyAt(from, size uintptr) uintptr {
	at := alloc(size)
	copyMemory(at, from, size)
	return at
}

func (v Value) MapIndex(key Value) Value {
	v.must(Map, "MapIndex")
	m := uint32(v.word())
	if m == 0 {
		return Value{}
	}
	k := key
	k.flag &^= flagReadOnly
	size, value := v.typ.entry()
	at := mapFind(v.typ.key.id, m, k.assignTo(v.typ.key, "reflect.Value.MapIndex").inMemory(), size, value)
	if at == 0 {
		return Value{}
	}
	return Value{typ: v.typ.elem, flag: (v.flag | key.flag) & flagReadOnly, at: copyAt(at, v.typ.elem.size)}
}

// SetMapIndex sets an entry, or deletes it if elem is the zero Value.
func (v Value) SetMapIndex(key, elem Value) {
	v.must(Map, "SetMapIndex")
	if v.flag&flagReadOnly != 0 {
		panic("reflect: reflect.Value.SetMapIndex using value obtained using unexported field")
	}
	m := uint32(v.word())
	k := key.assignTo(v.typ.key, "reflect.Value.SetMapIndex").inMemory()
	size, value := v.typ.entry()
	if elem.typ == nil {
		if m != 0 {
			mapDelete(v.typ.key.id, m, k, size)
		}
		return
	}
	elem = elem.assignTo(v.typ.elem, "reflect.Value.SetMapIndex")
	elem.copyTo(mapPlace(v.typ.key.id, m, k, size, value))
}

func (v Value) MapKeys() []Value {
	v.must(Map, "MapKeys")
	keys := make([]Value, 0, v.Len())
	for it := v.MapRange(); it.Next(); {
		keys = append(keys, it.Key())
	}
	return keys
}

// MapIter walks over a map.
type MapIter struct {
	m     Value
	entry int
	key   uintptr // A copy, because the entry can move.
	state uint8   // 0 not started, 1 at an entry, 2 at the end
}

func (v Value) MapRange() *MapIter {
	if v.Kind() != Map {
		v.bad("MapRange")
	}
	return &MapIter{m: v}
}

func (it *MapIter) Next() bool {
	if it.m.typ == nil {
		panic("MapIter.Next called on an iterator that does not have an associated map Value")
	}
	m := uint32(it.m.word())
	switch it.state {
	case 0:
		it.entry = mapFirst(m)
	case 1:
		it.entry = mapNext(m, it.entry)
	default:
		panic("MapIter.Next called on exhausted iterator")
	}
	if it.entry < 0 {
		it.state = 2
		return false
	}
	it.state = 1
	size, _ := it.m.typ.entry()
	it.key = copyAt(mapEntry(m, it.entry, size), it.m.typ.key.size)
	return true
}

func (it *MapIter) check(what string) {
	if it.state == 0 {
		panic(what + " called before Next")
	}
	if it.state == 2 {
		panic(what + " called on exhausted iterator")
	}
}

func (it *MapIter) Key() Value {
	it.check("MapIter.Key")
	return Value{typ: it.m.typ.key, flag: it.m.flag & flagReadOnly, at: it.key}
}

func (it *MapIter) Value() Value {
	it.check("MapIter.Value")
	m := uint32(it.m.word())
	size, value := it.m.typ.entry()
	at := mapFind(it.m.typ.key.id, m, it.key, size, value)
	if at == 0 { // The key is a NaN, or the entry was deleted.
		// The high halves count how often the entries moved.
		if mapFirst(m)>>32 != it.entry>>32 {
			return Zero(it.m.typ.elem)
		}
		at = mapEntry(m, it.entry, size) + value
	}
	return Value{typ: it.m.typ.elem, flag: it.m.flag & flagReadOnly, at: copyAt(at, it.m.typ.elem.size)}
}

func (it *MapIter) Reset(v Value) {
	it.m = v
	it.state = 0
}

func (v Value) SetIterKey(it *MapIter)   { v.Set(it.Key()) }
func (v Value) SetIterValue(it *MapIter) { v.Set(it.Value()) }
