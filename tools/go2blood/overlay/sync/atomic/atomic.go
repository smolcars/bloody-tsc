// Package atomic replaces Go's: the runtime has these operations in Blood.
package atomic

import "unsafe"

//blood:rt.native.load_i32
func LoadInt32(addr *int32) (val int32)

//blood:rt.native.store_i32
func StoreInt32(addr *int32, val int32)

//blood:rt.native.swap_i32
func SwapInt32(addr *int32, new int32) (old int32)

//blood:rt.native.cas_i32
func CompareAndSwapInt32(addr *int32, old, new int32) (swapped bool)

//blood:rt.native.add_i32
func AddInt32(addr *int32, delta int32) (new int32)

//blood:rt.native.and_i32
func AndInt32(addr *int32, mask int32) (old int32)

//blood:rt.native.or_i32
func OrInt32(addr *int32, mask int32) (old int32)

type Int32 struct{ v int32 }

func (x *Int32) Load() int32 { return LoadInt32(&x.v) }

func (x *Int32) Store(val int32) { StoreInt32(&x.v, val) }

func (x *Int32) Swap(new int32) (old int32) { return SwapInt32(&x.v, new) }

func (x *Int32) CompareAndSwap(old, new int32) (swapped bool) {
	return CompareAndSwapInt32(&x.v, old, new)
}

func (x *Int32) Add(delta int32) (new int32) { return AddInt32(&x.v, delta) }

func (x *Int32) And(mask int32) (old int32) { return AndInt32(&x.v, mask) }

func (x *Int32) Or(mask int32) (old int32) { return OrInt32(&x.v, mask) }

//blood:rt.native.load_i64
func LoadInt64(addr *int64) (val int64)

//blood:rt.native.store_i64
func StoreInt64(addr *int64, val int64)

//blood:rt.native.swap_i64
func SwapInt64(addr *int64, new int64) (old int64)

//blood:rt.native.cas_i64
func CompareAndSwapInt64(addr *int64, old, new int64) (swapped bool)

//blood:rt.native.add_i64
func AddInt64(addr *int64, delta int64) (new int64)

//blood:rt.native.and_i64
func AndInt64(addr *int64, mask int64) (old int64)

//blood:rt.native.or_i64
func OrInt64(addr *int64, mask int64) (old int64)

type Int64 struct{ v int64 }

func (x *Int64) Load() int64 { return LoadInt64(&x.v) }

func (x *Int64) Store(val int64) { StoreInt64(&x.v, val) }

func (x *Int64) Swap(new int64) (old int64) { return SwapInt64(&x.v, new) }

func (x *Int64) CompareAndSwap(old, new int64) (swapped bool) {
	return CompareAndSwapInt64(&x.v, old, new)
}

func (x *Int64) Add(delta int64) (new int64) { return AddInt64(&x.v, delta) }

func (x *Int64) And(mask int64) (old int64) { return AndInt64(&x.v, mask) }

func (x *Int64) Or(mask int64) (old int64) { return OrInt64(&x.v, mask) }

//blood:rt.native.load_u32
func LoadUint32(addr *uint32) (val uint32)

//blood:rt.native.store_u32
func StoreUint32(addr *uint32, val uint32)

//blood:rt.native.swap_u32
func SwapUint32(addr *uint32, new uint32) (old uint32)

//blood:rt.native.cas_u32
func CompareAndSwapUint32(addr *uint32, old, new uint32) (swapped bool)

//blood:rt.native.add_u32
func AddUint32(addr *uint32, delta uint32) (new uint32)

//blood:rt.native.and_u32
func AndUint32(addr *uint32, mask uint32) (old uint32)

//blood:rt.native.or_u32
func OrUint32(addr *uint32, mask uint32) (old uint32)

type Uint32 struct{ v uint32 }

func (x *Uint32) Load() uint32 { return LoadUint32(&x.v) }

func (x *Uint32) Store(val uint32) { StoreUint32(&x.v, val) }

func (x *Uint32) Swap(new uint32) (old uint32) { return SwapUint32(&x.v, new) }

func (x *Uint32) CompareAndSwap(old, new uint32) (swapped bool) {
	return CompareAndSwapUint32(&x.v, old, new)
}

func (x *Uint32) Add(delta uint32) (new uint32) { return AddUint32(&x.v, delta) }

func (x *Uint32) And(mask uint32) (old uint32) { return AndUint32(&x.v, mask) }

func (x *Uint32) Or(mask uint32) (old uint32) { return OrUint32(&x.v, mask) }

//blood:rt.native.load_u64
func LoadUint64(addr *uint64) (val uint64)

//blood:rt.native.store_u64
func StoreUint64(addr *uint64, val uint64)

//blood:rt.native.swap_u64
func SwapUint64(addr *uint64, new uint64) (old uint64)

//blood:rt.native.cas_u64
func CompareAndSwapUint64(addr *uint64, old, new uint64) (swapped bool)

//blood:rt.native.add_u64
func AddUint64(addr *uint64, delta uint64) (new uint64)

//blood:rt.native.and_u64
func AndUint64(addr *uint64, mask uint64) (old uint64)

//blood:rt.native.or_u64
func OrUint64(addr *uint64, mask uint64) (old uint64)

type Uint64 struct{ v uint64 }

func (x *Uint64) Load() uint64 { return LoadUint64(&x.v) }

func (x *Uint64) Store(val uint64) { StoreUint64(&x.v, val) }

func (x *Uint64) Swap(new uint64) (old uint64) { return SwapUint64(&x.v, new) }

func (x *Uint64) CompareAndSwap(old, new uint64) (swapped bool) {
	return CompareAndSwapUint64(&x.v, old, new)
}

func (x *Uint64) Add(delta uint64) (new uint64) { return AddUint64(&x.v, delta) }

func (x *Uint64) And(mask uint64) (old uint64) { return AndUint64(&x.v, mask) }

func (x *Uint64) Or(mask uint64) (old uint64) { return OrUint64(&x.v, mask) }

//blood:rt.native.load_u64
func LoadUintptr(addr *uintptr) (val uintptr)

//blood:rt.native.store_u64
func StoreUintptr(addr *uintptr, val uintptr)

//blood:rt.native.swap_u64
func SwapUintptr(addr *uintptr, new uintptr) (old uintptr)

//blood:rt.native.cas_u64
func CompareAndSwapUintptr(addr *uintptr, old, new uintptr) (swapped bool)

//blood:rt.native.add_u64
func AddUintptr(addr *uintptr, delta uintptr) (new uintptr)

//blood:rt.native.and_u64
func AndUintptr(addr *uintptr, mask uintptr) (old uintptr)

//blood:rt.native.or_u64
func OrUintptr(addr *uintptr, mask uintptr) (old uintptr)

type Uintptr struct{ v uintptr }

func (x *Uintptr) Load() uintptr { return LoadUintptr(&x.v) }

func (x *Uintptr) Store(val uintptr) { StoreUintptr(&x.v, val) }

func (x *Uintptr) Swap(new uintptr) (old uintptr) { return SwapUintptr(&x.v, new) }

func (x *Uintptr) CompareAndSwap(old, new uintptr) (swapped bool) {
	return CompareAndSwapUintptr(&x.v, old, new)
}

func (x *Uintptr) Add(delta uintptr) (new uintptr) { return AddUintptr(&x.v, delta) }

func (x *Uintptr) And(mask uintptr) (old uintptr) { return AndUintptr(&x.v, mask) }

func (x *Uintptr) Or(mask uintptr) (old uintptr) { return OrUintptr(&x.v, mask) }

//blood:rt.native.load_pointer
func LoadPointer(addr *unsafe.Pointer) (val unsafe.Pointer)

//blood:rt.native.store_pointer
func StorePointer(addr *unsafe.Pointer, val unsafe.Pointer)

//blood:rt.native.swap_pointer
func SwapPointer(addr *unsafe.Pointer, new unsafe.Pointer) (old unsafe.Pointer)

//blood:rt.native.cas_pointer
func CompareAndSwapPointer(addr *unsafe.Pointer, old, new unsafe.Pointer) (swapped bool)

type Pointer[T any] struct{ v unsafe.Pointer }

func (x *Pointer[T]) Load() *T { return (*T)(LoadPointer(&x.v)) }

func (x *Pointer[T]) Store(val *T) { StorePointer(&x.v, unsafe.Pointer(val)) }

func (x *Pointer[T]) Swap(new *T) (old *T) { return (*T)(SwapPointer(&x.v, unsafe.Pointer(new))) }

func (x *Pointer[T]) CompareAndSwap(old, new *T) (swapped bool) {
	return CompareAndSwapPointer(&x.v, unsafe.Pointer(old), unsafe.Pointer(new))
}

type Bool struct{ v uint32 }

func (x *Bool) Load() bool { return LoadUint32(&x.v) != 0 }

func (x *Bool) Store(val bool) { StoreUint32(&x.v, b32(val)) }

func (x *Bool) Swap(new bool) (old bool) { return SwapUint32(&x.v, b32(new)) != 0 }

func (x *Bool) CompareAndSwap(old, new bool) (swapped bool) {
	return CompareAndSwapUint32(&x.v, b32(old), b32(new))
}

func b32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// Value points to a copy of the interface value, which is too large to change in one step.
type Value struct{ p Pointer[any] }

func (v *Value) Load() (val any) {
	if p := v.p.Load(); p != nil {
		return *p
	}
	return nil
}

func (v *Value) Store(val any) {
	if val == nil {
		panic("sync/atomic: store of nil value into Value")
	}
	v.p.Store(&val)
}

func (v *Value) Swap(new any) (old any) {
	if new == nil {
		panic("sync/atomic: swap of nil value into Value")
	}
	if p := v.p.Swap(&new); p != nil {
		return *p
	}
	return nil
}

func (v *Value) CompareAndSwap(old, new any) (swapped bool) {
	if new == nil {
		panic("sync/atomic: compare and swap of nil value into Value")
	}
	for {
		p := v.p.Load()
		if p == nil && old != nil || p != nil && *p != old {
			return false
		}
		if v.p.CompareAndSwap(p, &new) {
			return true
		}
	}
}
