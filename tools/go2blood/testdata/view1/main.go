package main

import "os"

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func change(b []byte, s string) string {
	b[0] = 'x'
	return s
}

type pair struct{ a, b string }

func kind(b []byte) string {
	switch string(b) {
	case "one":
		b[0] = '?'
		return "first " + string(b)
	case "two", "three":
		return "more"
	}
	return "none"
}

func called(b []byte) string {
	switch string(b) {
	case change(b, "no"):
		return "no"
	case "abc":
		return "abc"
	}
	return "changed"
}

func main() {
	b := []byte("abc")
	// The bytes change after the conversion.
	if string(b) == change(b, "abc") {
		out("same")
	}
	b[0] = 'a'
	if string(b) < change(b, "abd") {
		out("less")
	}
	b[0] = 'a'
	out(called(b))
	out(kind([]byte("one")) + ", " + kind([]byte("three")) + ", " + kind(nil))

	m := map[string]int{}
	b[0] = 'a'
	m[string(b)]++
	m[string(b)] += 2
	b[0] = 'b'
	m[string(b)] = 5
	b[0] = 'c'
	if _, ok := m[string(b)]; !ok && m["abc"] == 3 && m["bbc"] == 5 && len(m) == 2 {
		out("the map keeps its keys")
	}
	b[0] = 'b'
	if v, ok := m[string(b)]; ok && v == m[string(b)] {
		out("found")
	}
	p := map[pair]int{{"cbc", "k"}: 7}
	b[0] = 'c'
	if p[pair{string(b), "k"}] == 7 {
		out("in a struct")
	}
	var a any = "cbc"
	if a == string(b) && a != any(string(b[1:])) {
		out("interface")
	}
	s := string(b)
	b[0] = 'z'
	if s == "cbc" && string(b[:1])+"!" == "z!" {
		out("a copy where it stays")
	}
}
