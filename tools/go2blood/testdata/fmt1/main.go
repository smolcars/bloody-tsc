// Command fmt1 prints a table of formats and values.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Color uint8

func (c Color) String() string { return fmt.Sprintf("color-%d", uint8(c)) }

type Celsius float64

type point struct {
	X, Y int
}

type tree struct {
	Name  string
	Left  *tree
	Kids  []*tree
	Any   any
	Color Color
	inner Color
	err   error
}

type stringy struct{ s string }

func (s *stringy) String() string { return "<" + s.s + ">" }

type goer struct{}

func (goer) GoString() string { return "goer!" }

type formatter struct{ n int }

func (f formatter) Format(s fmt.State, verb rune) {
	w, hasW := s.Width()
	p, hasP := s.Precision()
	fmt.Fprintf(s, "[%c %d %v %d %v %v %v %d]", verb, w, hasW, p, hasP, s.Flag('+'), s.Flag('#'), f.n)
}

type failure struct{ code int }

func (f *failure) Error() string { return fmt.Sprint("failure ", f.code) }

type myErrors []error

func (m myErrors) Error() string   { return "many" }
func (m myErrors) Unwrap() []error { return m }

func main() {
	verbs := strings.Fields("%v %+v %#v %T %d %+d %5d %-5d| %05d %x %X %#x %o %#o %O %b %c %q %#q %U %#U %s %10s %-10s| %.2s %e %E %f %.2f %8.3f %+.2e %g %G %.3g %t %p %08.3f %x|% x %6.2v %-08d| %+q %#+v")
	four := 4
	values := []any{
		nil, true, false, 0, 1, -42, int8(-128), uint8(200), int64(1) << 62, uint64(1<<64 - 1), uintptr(4096), 'x', '世', '\u0000', rune(0x10ffff),
		0.0, 1.0, -1.5, 3.14159265358979, 1e21, 1e20, 1e-7, 123456789.0, float32(0.1), 1.0 / 3, Celsius(36.6), 5e-324, 1.7976931348623157e308,
		"", "hello", "héllo, wörld", "tab\tquote\"back`tick", "\xff\xfe", "日本語", []byte("bytes"), []byte{}, []byte(nil), [3]byte{1, 2, 3},
		Color(7), []Color{1, 2}, map[Color]string{3: "c", 1: "a", 2: "b"}, map[string]int{"z": 1, "a": 2, "m": 3}, map[string]int(nil),
		point{1, 2}, &point{3, 4}, []point{{1, 2}, {3, 4}}, []*point{nil}, struct{}{}, struct {
			A int
			b string
		}{1, "x"},
		tree{Name: "root", Kids: []*tree{nil}, Any: point{5, 6}, Color: 1, inner: 2}, &tree{Any: []any{1, "a", nil, 2.5}, err: errors.New("bad")},
		&stringy{"in"}, stringy{"in"}, goer{}, formatter{8}, &failure{3}, errors.New("plain"), myErrors{errors.New("a")},
		[]string{"a", "b c"}, []string(nil), []string{}, [2]bool{true, false}, []int{1, 2, 3}, [][]int{{1}, {2, 3}}, []any{1, "x", nil, []int{4}},
		complex(1, -2), complex64(complex(0.5, 0.25)), []float64{1, 2.5}, []error{errors.New("e1"), nil}, [2]*int{nil, nil}, (*int)(nil), (*tree)(nil), (func())(nil), []uint8("x"), []int32{65, 66},
		error(nil), struct{ e error }{errors.New("inside")}, struct{ c Color }{4}, struct{ C Color }{4}, map[point]bool{{2, 1}: true, {1, 9}: false}, []rune("ab"),
	}
	for _, v := range values {
		for _, verb := range verbs {
			verb = strings.ReplaceAll(verb, "|%", "% ")
			if strings.HasPrefix(verb, "%p") && v != nil { // addresses differ
				continue
			}
			text := fmt.Sprintf(verb, v)
			if showsAddress(verb, v) {
				text = "an address"
			}
			line("%s of %T: %s", verb, v, text)
		}
	}
	line("%d %s", 1)
	line("%d", 1, 2, "x")
	line("%!", 1)
	line("%z %", 1)
	line("%[2]d %[1]d %d", 1, 2)
	line("%[3]d", 1)
	line("%[2]*[1]d|%-*d|%.*f|%*d", 3, 5, 4, 7, 2, 1.23456, -6, 9)
	line("%[1]v %[1]q %[1]x", "again")
	line("%v %v", &four != nil, *&four)
	line("%6.3d|%-6.3d|%+.3d|% d|% 05d", 7, 7, 7, 7, 7)
	line("%t", "x")
	line("%s %v %d", []any{nil, 1, "a"}, map[string]any{"k": nil}, []any{"q", 1.5})
	line("100%% %c%c", 'o', 'k')
	line("%s", fmt.Sprint("a", 1, 2, "b", "c", 3.0, nil, true, false))
	line("%q", fmt.Sprintln("a", 1, true, nil))
	line("%08.3f|%+08.3f|%-8.3f|% .3f|%#.0f|%#g", 3.14159, 3.14159, 3.14159, 3.14159, 3.0, 3.0)
	line("%x %X % x %#x % #x", "hello", []byte("hello"), "hello", "hello", "hello")
	line("%+v", struct {
		P *point
		M map[string]*point
	}{nil, map[string]*point{"a": nil}})

	wrapped := fmt.Errorf("outer %d: %w", 1, &failure{9})
	line("%v %+v %q %T", wrapped, wrapped, wrapped, wrapped)
	var f *failure
	line("%v %v", errors.As(wrapped, &f), f)
	g, ok := errors.AsType[*failure](wrapped)
	line("%v %v", g, ok)
	line("%v %v", errors.Is(wrapped, f), errors.Is(wrapped, errors.ErrUnsupported))
	two := fmt.Errorf("%w and %w", errors.ErrUnsupported, wrapped)
	line("%v %v %v %T", two, errors.Is(two, errors.ErrUnsupported), errors.Is(two, g), two)
	line("%v|%v", errors.Join(errors.New("x"), nil, errors.New("y")), errors.Join(nil, nil))
	line("%v", fmt.Errorf("%w %d", "no error", 5))
	line("%s", fmt.Append(nil, "app", 1, 2))

	var name string
	var n int
	var x float64
	count, err := fmt.Sscanf("abc 12 1.5", "%s %d %g", &name, &n, &x)
	line("%d %v %q %d %g", count, err, name, n, x)
	count, err = fmt.Sscan("7 word", &n, &name)
	line("%d %v %d %s", count, err, n, name)
	// Scanning text that does not fit panics and recovers inside fmt, which the translation cannot do.
	write(out)
}

// showsAddress says whether a verb prints the address of something in v, which differs in each run.
func showsAddress(verb string, v any) bool {
	switch v := v.(type) {
	case *tree:
		return v != nil // its field err is not exported, so fmt can't call Error
	case struct{ e error }:
		return true
	case myErrors, []error, []*point, tree, *point:
	default:
		return false
	}
	return strings.Contains(verb, "#") || strings.ContainsAny(verb[len(verb)-1:], "dxXobOcUeEfgGt|")
}

var out []byte

func line(format string, args ...any) { out = append(fmt.Appendf(out, format, args...), '\n') }

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }
