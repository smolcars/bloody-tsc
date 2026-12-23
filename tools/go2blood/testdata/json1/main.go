// Command json1 writes and reads JSON in the ways that the compiler does, and prints the results.
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
	"time"

	tsjson "github.com/microsoft/TypeScript/tsc/internal/json"
)

// Tristate is small and has a method on its pointer, like core.Tristate.
type Tristate byte

func (t *Tristate) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "true":
		*t = 2
	case "false":
		*t = 1
	default:
		*t = 0
	}
	return nil
}

func (t Tristate) MarshalJSON() ([]byte, error) {
	switch t {
	case 2:
		return []byte("true"), nil
	case 1:
		return []byte("false"), nil
	}
	return []byte("null"), nil
}

type Level int32

func (l Level) MarshalText() ([]byte, error) { return fmt.Appendf(nil, "level-%d", int32(l)), nil }

func (l *Level) UnmarshalText(text []byte) error {
	_, ok := strings.CutPrefix(string(text), "level-")
	if !ok || len(text) != 7 {
		return errors.New("bad level " + string(text))
	}
	*l = Level(text[6] - '0')
	return nil
}

// Wide is Level with 8 bytes. A slice of a smaller type with UnmarshalText on its pointer does not work
// in the translation: no pointer can point to each element.
type Wide int

func (w Wide) MarshalText() ([]byte, error) { return Level(w).MarshalText() }

func (w *Wide) UnmarshalText(text []byte) error {
	var l Level
	err := l.UnmarshalText(text)
	*w = Wide(l)
	return err
}

// Pair writes itself as an array.
type Pair struct{ A, B string }

func (p *Pair) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, s := range []string{p.A, p.B} {
		if err := enc.WriteToken(jsontext.String(s)); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndArray)
}

func (p *Pair) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var both []string
	if err := json.UnmarshalDecode(dec, &both); err != nil {
		return err
	}
	if len(both) != 2 {
		return fmt.Errorf("a pair has 2 strings, not %d", len(both))
	}
	p.A, p.B = both[0], both[1]
	return nil
}

type Zeroer struct{ N int }

func (z Zeroer) IsZero() bool { return z.N == 7 }

type Base struct {
	ID   int    `json:"id"`
	Kind string `json:"kind,omitempty"`
}

type Deep struct {
	*Base
	Extra bool `json:"extra"`
}

type Options struct {
	Strict  Tristate            `json:"strict,omitzero"`
	NoEmit  Tristate            `json:"noEmit,omitzero"`
	Level   Level               `json:"level"`
	Levels  []Wide              `json:"levels,omitempty"`
	Target  uint8               `json:"target,omitzero"`
	Name    string              `json:"name"`
	Paths   map[string][]string `json:"paths,omitempty"`
	ByLevel map[Level]int       `json:"byLevel,omitempty"`
	Pair    Pair                `json:"pair,omitzero"`
	PairPtr *Pair               `json:"pairPtr,omitempty"`
	Any     any                 `json:"any,omitzero"`
	Raw     jsontext.Value      `json:"raw,omitzero"`
	F       float64             `json:"f,omitzero"`
	F32     float32             `json:"f32,omitzero"`
	Quoted  int                 `json:"quoted,string,omitzero"`
	Bytes   []byte              `json:"bytes,omitempty"`
	Arr     [3]int8             `json:"arr,omitzero"`
	Zero    Zeroer              `json:"zero,omitzero"`
	Next    *Options            `json:"next,omitempty"`
	Ignored string              `json:"-"`
	Case    int                 `json:"CaseLess,case:ignore,omitzero"`
	private int
	Base
	Rest map[string]any `json:",embed"`
}

type List struct {
	Items []*Base
	Deep  Deep
	Fn    *int
	Face  fmt.Stringer
}

func main() {
	values := []any{
		nil, true, 0, -5, uint64(math.MaxUint64), 1.5, 1e21, 1e-7, float32(0.1), 100.0, "text", "quote\" \\ / \b\f\n\r\t \x01 <>& \u2028 é 世 😀",
		[]int{1, 2}, []int(nil), []string{}, map[string]int{"b": 1, "a": 2}, map[int]bool{2: true, 1: false}, map[string]any(nil), [2]string{"x"},
		struct{}{}, Base{1, ""}, &Base{2, "k"}, (*Base)(nil), Tristate(2), Level(3), &Pair{"l", "r"}, Pair{"by", "value"}, []Pair{{"1", "2"}},
		Options{}, Options{Strict: 2, NoEmit: 1, Level: 4, Levels: []Wide{1, 2}, Target: 9, Name: "n", Paths: map[string][]string{"*": {"a", "b"}},
			ByLevel: map[Level]int{1: 10}, Pair: Pair{"p", "q"}, PairPtr: &Pair{"r", "s"}, Any: map[string]any{"k": []any{1.0, "2", nil, false}},
			Raw: jsontext.Value(`{"raw": [1, 2 ]}`), F: 2.25, F32: 3.5, Quoted: 12, Bytes: []byte("bytes"), Arr: [3]int8{1, -2, 3},
			Zero: Zeroer{7}, Next: &Options{Name: "next"}, Ignored: "no", Case: 3, Base: Base{5, "base"}, Rest: map[string]any{"more": 1.0}},
		List{Items: []*Base{{ID: 1}, nil}}, List{Deep: Deep{&Base{ID: 9}, true}},
		map[string]Tristate{"a": 1}, []any{map[string]any{}, []any{}}, jsontext.Value("[1]"),
		math.NaN(), make(chan int), "\xff", func() {}, map[string]any{"bad": math.Inf(1)}, map[Base]int{{}: 1},
		time.Second, struct {
			T time.Time
		}{time.Date(2024, 2, 29, 12, 30, 45, 120, time.UTC)},
	}
	for i, v := range values {
		data, err := json.Marshal(v, json.Deterministic(true))
		line("%d %T: %s | %v", i, v, data, err)
		data, err = tsjson.MarshalIndent(v, "", "  ")
		if reflect.ValueOf(v).Kind() != reflect.Map { // in any order
			line("%s | %v", data, err)
		}
	}

	texts := []string{
		`{}`, `null`, `{"strict": true, "noEmit": false, "level": "level-3", "levels": ["level-1"], "target": 200, "name": "a\u00e9\ud83d\ude00\n"}`,
		`{"paths": {"*": ["x"], "b": []}, "byLevel": {"level-1": 5}, "pair": ["1","2"], "pairPtr": ["3","4"], "any": {"a": [1, "b", null, true]}, "raw": {"x" : 1}}`,
		`{"f": 1e3, "f32": 0.1, "quoted": "77", "bytes": "Ynl0ZXM=", "arr": [1,2,3], "next": {"name": "deep", "next": {"id": 4}}, "caseless": 8}`,
		`{"id": 3, "kind": "k", "unknown": [1, {"a": 2}], "other": "o"}`,
		`{"target": 300}`, `{"target": -1}`, `{"target": 1.5}`, `{"name": 5}`, `{"level": "x"}`, `{"pair": ["1"]}`, `{"arr": [1]}`, `{"arr": [1,2,3,4]}`,
		`{"name": "a", "name": "b"}`, `{"name": "a"`, `{"name" "a"}`, `[1, 2`, `{"name": "a",}`, `tru`, `{"name": "\x"}`, `{"name": "\ud800"}`, ``, `{} {}`,
		"{\"name\": \"\xff\"}", `{"any": 1e999}`, `{"paths": {"a": [1]}}`, `{"next": {"next": {"levels": ["level-1", "level-x"]}}}`, `{"any": {"a": 1, "a": 2}}`,
		`{"quoted": 5}`, `{"id": 9007199254740993}`, `{"f": 0.1234567890123456789, "f32": 1e40}`, `{"strict": null, "raw": null}`,
	}
	for _, text := range texts {
		var o Options
		err := json.Unmarshal([]byte(text), &o)
		back, err2 := json.Marshal(o, json.Deterministic(true))
		line("%s =>\n  %v\n  %s %v", text, err, back, err2)
		var syntax *jsontext.SyntacticError
		var semantic *json.SemanticError
		if errors.As(err, &syntax) {
			line("  syntax at %d %q", syntax.ByteOffset, syntax.JSONPointer)
		}
		if errors.As(err, &semantic) {
			line("  semantic at %d %q %v %v", semantic.ByteOffset, semantic.JSONPointer, semantic.JSONKind, semantic.GoType)
		}
		var a any
		err = tsjson.Unmarshal([]byte(text), &a)
		line("  %v %v", a, err)
	}

	var list List
	line("%v", json.Unmarshal([]byte(`{"Items": [{"id": 1}, null, {"kind": "z"}], "Deep": {"id": 5, "extra": true}, "Fn": 4}`), &list))
	line("%d %v %+v %v %d %v", len(list.Items), list.Items[1] == nil, *list.Items[2], list.Deep.Extra, list.Deep.ID, *list.Fn)
	line("%v", json.Unmarshal([]byte(`{"Face": 1}`), &list))
	line("%v", json.Unmarshal([]byte(`{}`), list))
	line("%v", json.Unmarshal([]byte(`{"nope": 1}`), &Base{}, json.RejectUnknownMembers(true)))
	keep := map[string]*Base{"a": {1, "old"}}
	line("%v %v %v", json.Unmarshal([]byte(`{"a": {"id": 2}, "b": {"id": 3}}`), &keep), *keep["a"], *keep["b"])
	var n struct {
		I8 int8
		U  uint
		P  **int
		M  map[string]map[string]int
	}
	line("%v %+v %v %v", json.Unmarshal([]byte(`{"I8": -128, "U": 7, "P": 3, "M": {"x": {"y": 1}}}`), &n), n.I8, **n.P, n.M)
	var when struct{ T time.Time }
	line("%v %v", json.Unmarshal([]byte(`{"T": "2024-02-29T12:30:45.5+02:00"}`), &when), when.T.UTC())
	line("%v", json.Unmarshal([]byte(`{"T": "yesterday"}`), &when))

	tokens()
}

// tokens reads token by token and writes the same with an encoder.
func tokens() {
	dec := jsontext.NewDecoder(strings.NewReader(`{"a": [1, true, null, "x\ty"], "b": {"c": -1.5e3}} [2]`))
	var b strings.Builder
	enc := jsontext.NewEncoder(&b, jsontext.WithIndent("\t"), jsontext.SpaceAfterColon(true))
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			line("%v %v", err, err == io.EOF)
			break
		}
		line("%v %s at %d, %s, depth %d", tok.Kind(), tok, dec.InputOffset(), dec.StackPointer(), dec.StackDepth())
		if err := enc.WriteToken(tok); err != nil {
			line("%v", err)
		}
	}
	line("%s", b.String())
	dec = jsontext.NewDecoder(strings.NewReader(`{"skip": [1, [2]], "v": {"k": 1}}`))
	line("%v %v", dec.PeekKind(), dec.PeekKind() == jsontext.KindBeginObject)
	dec.ReadToken()
	dec.ReadToken()
	line("%v", dec.SkipValue())
	dec.ReadToken()
	v, err := dec.ReadValue()
	line("%s %v %v", v, err, v.Kind())
	v = jsontext.Value(` { "b" : [ 1 , 2 ] , "a" : 1.0 } `)
	line("%v %v", v.IsValid(), v.Compact())
	line("%s", v)
	line("%v %s", v.Canonicalize(), v)
	line("%v %s", v.Indent(jsontext.WithIndent("  ")), v)
	line("%v", enc.WriteToken(jsontext.EndObject))
	line("%v", enc.WriteValue(jsontext.Value(`{"a":}`)))
	quoted, err := jsontext.AppendQuote(nil, "a\"b\u0000")
	line("%s %v", quoted, err)
	plain, err := jsontext.AppendUnquote(nil, `"\u0041\n"`)
	line("%q %v", plain, err)
	line("%s %s", jsontext.Int(-3), jsontext.Float(2.5))
}

// Go picks "cannot" or "unable to" anew for each process.
func line(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	write([]byte(strings.ReplaceAll(text, "json: unable to", "json: cannot") + "\n"))
}

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }
