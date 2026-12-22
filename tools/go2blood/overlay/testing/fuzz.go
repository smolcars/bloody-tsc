package testing

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

// F is a fuzz test. Like go test without -fuzz, it only runs the inputs that it was given: those of
// Add, and the files in testdata/fuzz.
type F struct {
	*common
	t     *T
	seeds [][]any
}

func (f *F) Add(args ...any) { f.seeds = append(f.seeds, args) }

// Fuzz calls a function whose arguments are a *T and the parts of an input.
func (f *F) Fuzz(ff any) {
	fn := reflect.ValueOf(ff)
	run := func(name string, input []any) {
		f.t.Run(name, func(t *T) {
			args := []reflect.Value{reflect.ValueOf(t)}
			for _, a := range input {
				args = append(args, reflect.ValueOf(a))
			}
			fn.Call(args)
		})
	}
	for i, input := range f.seeds {
		run("seed#"+strconv.Itoa(i), input)
	}
	dir := filepath.Join("testdata/fuzz", f.t.name)
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		text, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			f.t.Fatal(err)
		}
		input, err := parseInput(string(text))
		if err != nil {
			f.t.Fatalf("%s: %v", file.Name(), err)
		}
		run(file.Name(), input)
	}
}

// parseInput reads a file that go test -fuzz wrote: each line is a conversion, such as string("x").
func parseInput(text string) ([]any, error) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if lines[0] != "go test fuzz v1" {
		return nil, fmt.Errorf("unknown format %q", lines[0])
	}
	var input []any
	for _, line := range lines[1:] {
		typ, value, _ := strings.Cut(strings.TrimSuffix(strings.TrimSpace(line), ")"), "(")
		var x any
		var err error
		switch typ {
		case "string":
			x, err = strconv.Unquote(value)
		case "[]byte":
			var s string
			s, err = strconv.Unquote(value)
			x = []byte(s)
		case "bool":
			x, err = strconv.ParseBool(value)
		case "int":
			x, err = strconv.Atoi(value)
		case "float64":
			x, err = strconv.ParseFloat(value, 64)
		default:
			err = fmt.Errorf("unknown type %q", typ)
		}
		if err != nil {
			return nil, err
		}
		input = append(input, x)
	}
	return input, nil
}
