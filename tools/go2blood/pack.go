package main

import (
	"encoding/binary"
	"fmt"
	"go/types"
	"strings"
)

// The files that //go:embed puts into a variable are not in the constants that are copied to the heap at each start: a
// program needs few of them. Each is a constant of its own, and rt.file unpacks it when the variable is read.

type embedded struct {
	text   string
	packed []byte
}

// addFile stores the file of a variable. The variable itself starts as zero and later keeps the text.
func (t *Translator) addFile(v *types.Var, text string) {
	f := &embedded{text: text}
	t.embedded[v] = f
	t.static.zero(v)
	t.packing.Go(func() { f.packed = pack([]byte(text)) })
}

// writeFile writes the file of a variable, and a function with the name of the variable that gives its text.
func (t *Translator) writeFile(v *types.Var) {
	f := t.embedded[v]
	data, packed := f.packed, len(f.packed) < len(f.text)/10*9
	if !packed {
		data = []byte(f.text)
	}
	data = append(data, make([]byte, roundUp(int64(len(data)), 8)-int64(len(data)))...)
	name := t.globals[v]
	name = name[strings.LastIndexByte(name, '.')+1:]
	ns := namespace(v.Pkg().Path())
	words := t.names.get(ns, strings.TrimPrefix(name, "r#")+"_file", "file "+t.globals[v])
	out := t.file(ns, "files")
	fmt.Fprintf(&out.body, "\n@inline(never)\npub fn %s() -> rt.Str needs { rt.Go } { rt.file(%d, %s, %d, %v) }\nconst %s: [u64; %d] = [",
		name, t.static.varHandle(v)*8, words, len(f.text), packed, words, len(data)/8)
	for at := 0; at < len(data); at += 8 {
		if at%64 == 0 {
			out.body.WriteString("\n   ")
		}
		fmt.Fprintf(&out.body, " %d,", binary.LittleEndian.Uint64(data[at:]))
	}
	out.body.WriteString("\n]\n")
}

// pack makes a text smaller, in a form that unpacks as fast as memory can be written. unpack in rt/file.blood describes it.
func pack(s []byte) []byte {
	const (
		window = 1 << 16
		tries  = 32
		least  = 4
		most   = 1024 // More would only take time.
	)
	// The longest copy for each place, among the last places with the same four bytes.
	type copied struct{ n, back int32 }
	longest := make([]copied, len(s)+1)
	last := make([]int32, 1<<17) // One more than the place, so 0 is none.
	before := make([]int32, len(s))
	for i := 0; i+least <= len(s); i++ {
		h := binary.LittleEndian.Uint32(s[i:]) * 2654435761 >> 15
		best := copied{}
		for j, n := int(last[h])-1, 0; j >= 0 && i-j < window && n < tries && best.n < most; j, n = int(before[j])-1, n+1 {
			if at := i + int(best.n); at >= len(s) || s[j+int(best.n)] != s[at] {
				continue
			}
			k := 0
			for k < most && i+k < len(s) && s[j+k] == s[i+k] {
				k++
			}
			if k > int(best.n) {
				best = copied{int32(k), int32(i - j)}
			}
		}
		if best.n >= least {
			longest[i] = best
		}
		before[i] = last[h]
		last[h] = int32(i + 1)
	}
	// From the end: how many bytes the rest takes, and how long the copy here is for that.
	cost := make([]int32, len(s)+1)
	take := make([]int32, len(s)+1)
	for i := len(s) - 1; i >= 0; i-- {
		cost[i] = cost[i+1] + 1
		n := longest[i].n
		for k := n; k >= least; k-- {
			if k < n-8 && k > 18 {
				k = 18 // The longest that needs no byte for its length.
			}
			if c := 3 + (k-least+240)/255 + cost[i+int(k)]; c < cost[i] {
				cost[i], take[i] = c, k
			}
		}
	}
	var out []byte
	more := func(n int) {
		if n >= 15 {
			for n -= 15; n >= 255; n -= 255 {
				out = append(out, 255)
			}
			out = append(out, byte(n))
		}
	}
	for i := 0; i < len(s); {
		to := i
		for to < len(s) && take[to] == 0 {
			to++
		}
		n := max(int(take[to])-least, 0)
		out = append(out, byte(min(to-i, 15)<<4|min(n, 15)))
		more(to - i)
		out = append(out, s[i:to]...)
		if to < len(s) {
			out = binary.LittleEndian.AppendUint16(out, uint16(longest[to].back))
			more(n)
			to += n + least
		}
		i = to
	}
	return out
}
