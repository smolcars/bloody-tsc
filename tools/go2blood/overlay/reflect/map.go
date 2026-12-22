package reflect

func MakeMap(t Type) Value { return MakeMapWithSize(t, 0) }

func MakeMapWithSize(t Type, n int) Value {
	if t.Kind() != Map {
		panic("reflect.MakeMapWithSize of non-map type")
	}
	r := t.common()
	return Value{typ: r, flag: flagWord, at: uintptr(mapMake(r.id, n))}
}

func (v Value) MapIndex(key Value) Value {
	v.must(Map, "MapIndex")
	m := uint32(v.word())
	if m == 0 {
		return Value{}
	}
	k := key
	k.flag &^= flagReadOnly
	at := mapFind(v.typ.id, m, k.assignTo(v.typ.key, "reflect.Value.MapIndex").inMemory())
	if at == 0 {
		return Value{}
	}
	return Value{typ: v.typ.elem, flag: (v.flag | key.flag) & flagReadOnly, at: at}
}

// SetMapIndex sets an entry, or deletes it if elem is the zero Value.
func (v Value) SetMapIndex(key, elem Value) {
	v.must(Map, "SetMapIndex")
	if v.flag&flagReadOnly != 0 {
		panic("reflect: reflect.Value.SetMapIndex using value obtained using unexported field")
	}
	m := uint32(v.word())
	k := key.assignTo(v.typ.key, "reflect.Value.SetMapIndex").inMemory()
	if elem.typ == nil {
		if m != 0 {
			mapDelete(v.typ.id, m, k)
		}
		return
	}
	elem = elem.assignTo(v.typ.elem, "reflect.Value.SetMapIndex")
	elem.copyTo(mapPlace(v.typ.id, m, k))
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
	state uint8 // 0 not started, 1 at an entry, 2 at the end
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
	it.state = 1
	if it.entry < 0 {
		it.state = 2
	}
	return it.state == 1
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
	return Value{typ: it.m.typ.key, flag: it.m.flag & flagReadOnly, at: mapKey(it.m.typ.id, uint32(it.m.word()), it.entry)}
}

func (it *MapIter) Value() Value {
	it.check("MapIter.Value")
	return Value{typ: it.m.typ.elem, flag: it.m.flag & flagReadOnly, at: mapValue(it.m.typ.id, uint32(it.m.word()), it.entry)}
}

func (it *MapIter) Reset(v Value) {
	it.m = v
	it.state = 0
}

func (v Value) SetIterKey(it *MapIter)   { v.Set(it.Key()) }
func (v Value) SetIterValue(it *MapIter) { v.Set(it.Value()) }
