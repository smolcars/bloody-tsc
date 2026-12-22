package main

import (
	"math"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type Inner struct{ v int }

func (i Inner) Val() int  { return i.v }
func (i *Inner) Ptr() int { return i.v * 2 }

type Outer struct{ *Inner }

type HasVal interface{ Val() int }

func seq2(yield func(int, string) bool) {
	if !yield(1, "a") {
		return
	}
	if !yield(2, "b") {
		return
	}
	yield(3, "c")
}

func testRangeFuncRet() int {
	for k := range seq2 {
		if k == 2 {
			return 20
		}
	}
	return 0
}

func main() {
	// 1. Per-iteration loop variables (Go 1.22+)
	var fns []func() int
	for i := 0; i < 3; i++ {
		fns = append(fns, func() int { return i })
	}
	out("for_cap=" + strconv.Itoa(fns[0]()) + "," + strconv.Itoa(fns[1]()) + "," + strconv.Itoa(fns[2]()))

	var rfns []func() int
	for i, v := range []int{10, 20, 30} {
		rfns = append(rfns, func() int { return i + v })
	}
	out("range_cap=" + strconv.Itoa(rfns[0]()) + "," + strconv.Itoa(rfns[1]()) + "," + strconv.Itoa(rfns[2]()))

	// 2. Struct & array value copy semantics + range over array vs &array
	arr := [3]int{1, 2, 3}
	arr2 := arr
	arr2[0] = 99
	out("arr_copy=" + strconv.Itoa(arr[0]) + "," + strconv.Itoa(arr2[0]))

	sumCopy := 0
	for i, v := range arr {
		arr[2] = 50
		sumCopy += i + v
	}
	arr = [3]int{1, 2, 3}
	sumPtr := 0
	for i, v := range &arr {
		arr[2] = 50
		sumPtr += i + v
	}
	out("range_arr=" + strconv.Itoa(sumCopy) + "," + strconv.Itoa(sumPtr))

	// 3. 3-index slice & overlapping copy & self-append
	base := []int{1, 2, 3, 4}
	sub := base[:2:2]
	ext := append(sub, 99)
	out("sub3=" + strconv.Itoa(base[2]) + "," + strconv.Itoa(ext[2]))

	ov := []int{1, 2, 3, 4, 5}
	copy(ov[1:], ov)
	out("copy_ov=" + strconv.Itoa(ov[0]) + "," + strconv.Itoa(ov[1]) + "," + strconv.Itoa(ov[2]) + "," + strconv.Itoa(ov[3]) + "," + strconv.Itoa(ov[4]))

	sa := make([]int, 2, 10)
	sa[0], sa[1] = 7, 8
	sa = append(sa, sa...)
	out("self_app=" + strconv.Itoa(sa[0]) + "," + strconv.Itoa(sa[1]) + "," + strconv.Itoa(sa[2]) + "," + strconv.Itoa(sa[3]))

	// 4. Invalid UTF-8 & rune conversions & strings.IndexRune
	bad := "a\xff\xc0\x80\xed\xa0\x80b"
	rs := []rune(bad)
	out("bad_runes=" + strconv.Itoa(len(rs)) + "," + strconv.FormatBool(rs[1] == utf8.RuneError) + "," + strconv.Itoa(strings.IndexRune(bad, utf8.RuneError)))
	out("bad_from_runes=" + strconv.FormatBool(string([]rune{-1, 0xd800, 0x110000}) == "\uFFFD\uFFFD\uFFFD"))

	// 5. NaN and -0.0 as map keys + min/max
	fm := map[float64]int{}
	nan := math.NaN()
	nz := 0.0
	nz = -nz
	fm[nan] = 1
	fm[nan] = 2
	fm[0.0] = 10
	fm[nz] = 20
	_, hasNan := fm[nan]
	out("fmap=" + strconv.Itoa(len(fm)) + "," + strconv.FormatBool(hasNan) + "," + strconv.Itoa(fm[0.0]))
	out("min_nz=" + strconv.FormatBool(math.Signbit(min(nz, 0.0))) + "," + strconv.FormatBool(math.Signbit(max(nz, 0.0))) + "," + strconv.FormatBool(math.IsNaN(min(nan, 1.0))))

	// 6. Typed nil pointer in interface, promoted methods, method values/exprs
	var nilPtr *Inner
	var hv HasVal = Outer{&Inner{7}}
	var anyNil any = nilPtr
	mv := hv.Val
	me := Outer.Val
	out("iface_misc=" + strconv.FormatBool(anyNil == nil) + "," + strconv.Itoa(hv.Val()) + "," + strconv.Itoa(mv()) + "," + strconv.Itoa(me(Outer{&Inner{9}})))

	// 7. Labeled break/continue + goto + range over func
	cnt := 0
outer:
	for i := 0; i < 4; i++ {
		switch i {
		case 1:
			continue outer
		case 3:
			break outer
		}
		cnt += i
	}
	out("labels=" + strconv.Itoa(cnt) + " rf=" + strconv.Itoa(testRangeFuncRet()))
}
