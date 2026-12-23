package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
)

// Go's unit tests. With -tests, the packages it names get their _test.go files, the files of a package
// name_test become a package of their own, and a main program with a table of all tests is the root.
// The overlay package testing runs one test or all.

// testMain is the import path of the main program.
const testMain = modulePath + "/cmd/unittest"

// addTests finds the test files of the packages in f.tests and writes the main program.
func (f *finder) addTests() error {
	main := &source{path: testMain, imports: []string{"testing"}}
	f.found[main.path] = main
	for _, path := range f.tests {
		if err := f.add(path); err != nil {
			return err
		}
		main.imports = append(main.imports, path)
		dir, err := f.dir(path)
		if err != nil {
			return err
		}
		p, err := f.build.ImportDir(dir, 0)
		if err != nil {
			return err
		}
		if len(p.XTestGoFiles) == 0 {
			continue
		}
		x := &source{path: path + "_test"}
		for _, name := range p.XTestGoFiles {
			x.files = append(x.files, filepath.Join(dir, name))
		}
		for _, i := range p.XTestImports {
			if err := f.add(i); err != nil {
				return err
			}
			x.imports = append(x.imports, i)
		}
		f.found[x.path] = x
		f.order = append(f.order, x)
		main.imports = append(main.imports, x.path)
	}
	for _, path := range main.imports {
		if err := f.add(path); err != nil {
			return err
		}
	}
	f.order = append(f.order, main)
	return f.checkOrder()
}

// addTestFiles adds the files of the package itself to it, but for the tests of files that are left out.
func (f *finder) addTestFiles(s *source, p *build.Package, imports map[string]bool, leftOut func(string) bool) {
	if !slices.Contains(f.tests, s.path) {
		return
	}
	used := map[string]bool{}
	for _, name := range p.TestGoFiles {
		tested := strings.TrimSuffix(name, "_test.go") + ".go"
		if slices.Contains(p.GoFiles, tested) && leftOut(tested) {
			continue
		}
		used[name] = true
		s.files = append(s.files, filepath.Join(p.Dir, name))
	}
	for i, places := range p.TestImportPos {
		for _, at := range places {
			if used[filepath.Base(at.Filename)] {
				imports[i] = true
			}
		}
	}
}

// checkOrder reports a cycle: the tests of one package can need a second one whose tests need the first.
func (f *finder) checkOrder() error {
	done := map[string]bool{"unsafe": true, "C": true}
	for _, s := range f.order {
		for _, i := range s.imports {
			if !done[i] {
				return fmt.Errorf("the tests of %s and %s need each other: translate them one by one", s.path, i)
			}
		}
		done[s.path] = true
	}
	return nil
}

// testProgram writes the main program when the packages with the tests are loaded.
func testProgram(prog *Program, tests []string, without map[string]bool) string {
	var imports, table strings.Builder
	main := ""
	for _, path := range tests {
		for _, path := range []string{path, path + "_test"} {
			p := prog.Packages[path]
			if p == nil {
				continue
			}
			name := fmt.Sprintf("p%d", strings.Count(imports.String(), "\n"))
			used := false
			for _, fn := range testFuncs(p) {
				switch {
				case without[fn.Name()]:
				case fn.Name() == "TestMain":
					main, used = name+".TestMain", true
				case strings.HasPrefix(fn.Name(), "Fuzz"):
					fmt.Fprintf(&table, "\t{Name: %q, Fuzz: %s.%s},\n", fn.Name(), name, fn.Name())
					used = true
				default:
					fmt.Fprintf(&table, "\t{Name: %q, Test: %s.%s},\n", fn.Name(), name, fn.Name())
					used = true
				}
			}
			if !used {
				name = "_"
			}
			fmt.Fprintf(&imports, "\t%s %q\n", name, path)
		}
	}
	run := "m.Run()"
	if main != "" {
		run = main + "(m)"
	}
	return "package main\n\nimport (\n\t\"testing\"\n" + imports.String() + ")\n\n" +
		"var tests = []testing.Entry{\n" + table.String() + "}\n\n" +
		"func main() {\n\tm := testing.Start(tests)\n\t" + run + "\n\tm.Exit()\n}\n"
}

// testFuncs lists the tests of a package in the order of the source, as go test does.
func testFuncs(p *Package) []*types.Func {
	var list []*types.Func
	for _, f := range p.Files {
		for _, d := range f.Decls {
			d, ok := d.(*ast.FuncDecl)
			if !ok || d.Recv != nil {
				continue
			}
			fn, ok := p.Info.Defs[d.Name].(*types.Func)
			if !ok || fn.Signature().Params().Len() != 1 {
				continue
			}
			switch types.TypeString(fn.Signature().Params().At(0).Type(), nil) {
			case "*testing.T", "*testing.F", "*testing.M":
				for _, prefix := range []string{"Test", "Fuzz"} {
					rest, ok := strings.CutPrefix(d.Name.Name, prefix)
					if ok && (rest == "" || strings.ToLower(rest[:1]) != rest[:1] || rest[0] == '_' || rest[0] >= '0' && rest[0] <= '9') {
						list = append(list, fn)
					}
				}
			}
		}
	}
	return list
}
