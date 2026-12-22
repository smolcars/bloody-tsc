package reflect

import "unsafe"

// Memory is read and written by address: a field need not start at a multiple of 8, so there is no
// pointer to it. An address is a number here, as uintptr is everywhere.

//blood:rt.load<u8>
func load8(at uintptr) uint8

//blood:rt.load<u16>
func load16(at uintptr) uint16

//blood:rt.load<u32>
func load32(at uintptr) uint32

//blood:rt.load<u64>
func load64(at uintptr) uint64

//blood:rt.store<u8>
func store8(at uintptr, x uint8)

//blood:rt.store<u16>
func store16(at uintptr, x uint16)

//blood:rt.store<u32>
func store32(at uintptr, x uint32)

//blood:rt.store<u64>
func store64(at uintptr, x uint64)

//blood:rt.copy_mem
func copyMemory(to, from, size uintptr)

//blood:rt.zero_mem
func zeroMemory(at, size uintptr)

//blood:rt.native.alloc_at
func alloc(size uintptr) uintptr

//blood:rt.native.str_of_bits
func stringOf(bits uint64) string

//blood:rt.native.str_bits
func stringBits(s string) uint64

//blood:rt.native.ptr_at
func pointerAt(at uintptr) unsafe.Pointer

//blood:rt.native.bytes_at
func bytesAt(at uintptr, size, cap int) []byte

// An interface value: the number of its type, how it holds the value, and the value.

//blood:rt.native.iface_type
func ifaceType(i any) uint32

//blood:rt.native.iface_kind
func ifaceKind(i any) uint32

//blood:rt.native.iface_data
func ifaceData(i any) uint64

//blood:rt.native.iface_of
func makeIface(typ, kind uint32, data uint64) any

//blood:rt.native.lock
func lock(at *uint32)

//blood:rt.native.unlock
func unlock(at *uint32)

// Maps and calls need the Blood types, so the translator writes these: they choose by the number of
// the map or function type. Keys, values, arguments and results are addresses.

//blood:gen.map_make
func mapMake(typ uint32, hint int) uint32

//blood:gen.map_find
func mapFind(typ, m uint32, key uintptr) uintptr

//blood:gen.map_place
func mapPlace(typ, m uint32, key uintptr) uintptr

//blood:gen.map_delete
func mapDelete(typ, m uint32, key uintptr)

//blood:gen.map_key
func mapKey(typ, m uint32, entry int) uintptr

//blood:gen.map_value
func mapValue(typ, m uint32, entry int) uintptr

//blood:gen.map_clear
func mapClear(typ, m uint32)

//blood:rt.native.map_len
func mapLen(m uint32) int

//blood:rt.native.map_first
func mapFirst(m uint32) int

//blood:rt.native.map_next
func mapNext(m uint32, entry int) int

// callFunc calls the function value at fn. args and results point to one address for each value.
//
//blood:gen.call_func
func callFunc(typ uint32, fn uintptr, args, results []uintptr)
