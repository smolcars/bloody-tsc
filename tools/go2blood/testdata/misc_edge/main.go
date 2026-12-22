package main

import (
	"math"
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// 1. m[k] += f() and s[0] += f() where f mutates m[k] / s[0]
	m := map[string]int{"a": 10}
	fm := func() int { m["a"] = 100; return 5 }
	m["a"] += fm()
	out("map_compound=" + strconv.Itoa(m["a"]))

	s := []int{10}
	fs := func() int { s[0] = 100; return 5 }
	s[0] += fs()
	out("slice_compound=" + strconv.Itoa(s[0]))

	// 2. MinInt64 negation & wrap
	minI := int64(math.MinInt64)
	negMin := -minI
	out("neg_min=" + strconv.FormatInt(negMin, 10))

	// 3. Complex in interface equality
	var c1, c2 any = complex(1, 2), complex(1, 2)
	out("iface_complex_eq=" + strconv.FormatBool(c1 == c2))

	// 4. Negative shift count (commented out because Go panics; test zero/large shift)
	u := uint8(1)
	sh := 8
	out("shl_u8_8=" + strconv.Itoa(int(u<<sh)))

	// 5. select receive into interface var? (tested separately if compile error)
	// Test range over func assigning to interface? (same bind bug)
}
