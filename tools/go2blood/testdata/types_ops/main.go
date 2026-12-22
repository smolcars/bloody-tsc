package main

import (
	"math"
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

type blankKey struct {
	a int
	_ int
}

var staticI8 any = int8(-1)

func main() {
	// 1. iface_eq on arrays
	var a1, a2 any = [2]int{1, 2}, [2]int{1, 2}
	out("iface_arr_eq=" + strconv.FormatBool(a1 == a2))

	// 2. [1]any comparison (strings, NaN, -0.0)
	s1 := "hel"
	s2 := "lo"
	out("arr_any_str=" + strconv.FormatBool([1]any{s1 + s2} == [1]any{"hello"}))
	nan := math.NaN()
	out("arr_any_nan=" + strconv.FormatBool([1]any{nan} == [1]any{nan}))
	nz := 0.0
	nz = -nz
	out("arr_any_nz=" + strconv.FormatBool([1]any{nz} == [1]any{0.0}))

	// 3. chan direction in typeKey
	ch := make(chan int)
	var r <-chan int = ch
	var ai any = r
	_, okBidir := ai.(chan int)
	_, okRecv := ai.(<-chan int)
	_, okSend := ai.(chan<- int)
	out("chan_dir=" + strconv.FormatBool(okBidir) + "," + strconv.FormatBool(okRecv) + "," + strconv.FormatBool(okSend))

	// 4. string(int64) truncation
	var big int64 = (1 << 32) + 'A'
	s := string(big)
	out("str_int64_len=" + strconv.Itoa(len(s)) + " valid_fffd=" + strconv.FormatBool(s == "\uFFFD"))

	// 5. constant uint64 shift >= 2^63
	const hugeShift uint64 = 1 << 63
	x := 1
	out("huge_shift=" + strconv.Itoa(x<<hugeShift))

	// 6. map key struct with blank _ field
	m := map[blankKey]int{}
	m[blankKey{1, 2}] = 10
	m[blankKey{1, 3}] = 20
	out("blank_key_len=" + strconv.Itoa(len(m)) + " val=" + strconv.Itoa(m[blankKey{1, 0}]))

	// 7. static vs runtime int8(-1) in interface
	var dynI8 any = int8(-1)
	out("static_i8_eq=" + strconv.FormatBool(staticI8 == dynI8))
}
