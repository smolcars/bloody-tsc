package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

const modulePath = "github.com/microsoft/TypeScript/tsc"

// Package is one type-checked Go package.
type Package struct {
	Path   string
	Types  *types.Package
	Files  []*ast.File
	Info   *types.Info // nil for unsafe
	Errors []error     // the type errors
}

// source is a package before it is parsed.
type source struct {
	path    string
	files   []string
	imports []string
}

// Program is the loaded source and everything reached from the roots.
type Program struct {
	Fset     *token.FileSet
	Packages map[string]*Package
	Order    []*Package // as they are initialized: dependencies first
	ctx      *types.Context
	local    localTypes
	stays    *stays                  // or nil: see escape.go
	backward map[*ast.RangeStmt]bool // see iter.go
	goroot   string
	modcache string // where the source of the modules is
}

// finder finds the files of packages: in the overlay, in Go's library, in the TypeScript module and
// in the modules that it needs.
type finder struct {
	build   build.Context
	src     string
	overlay string            // a list of directories: the first one that has a package wins
	modules map[string]string // directory by module path
	cache   string            // where they all are
	tests   []string          // packages to load with their tests, see tests.go
	found   map[string]*source
	order   []*source // dependencies first
}

func (f *finder) dir(path string) (string, error) {
	if isModule(path) {
		return filepath.Join(f.src, strings.TrimPrefix(path, modulePath)), nil
	}
	if !strings.Contains(strings.Split(path, "/")[0], ".") {
		return filepath.Join(f.build.GOROOT, "src", path), nil
	}
	best := ""
	for mod := range f.modules {
		if (path == mod || strings.HasPrefix(path, mod+"/")) && len(mod) > len(best) {
			best = mod
		}
	}
	if best != "" {
		return filepath.Join(f.modules[best], strings.TrimPrefix(path, best)), nil
	}
	return filepath.Join(f.build.GOROOT, "src/vendor", path), nil
}

// add finds a package and what it imports. A package in the overlay replaces the one with its import
// path. If the overlay has a file named PARTIAL there, only files of the same name are replaced.
// With a file KEEP, only the original files that it names are used, also those for other systems.
func (f *finder) add(path string) error {
	if path == "unsafe" || path == "C" || f.found[path] != nil {
		return nil
	}
	s := &source{path: path}
	f.found[path] = s
	imports := map[string]bool{}
	names := map[string]bool{}
	var keep []string
	read := func(dir string) error {
		p, err := f.build.ImportDir(dir, 0)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		used := map[string]bool{}
		for _, name := range p.GoFiles {
			if !names[name] && (len(keep) == 0 || slices.Contains(keep, name)) {
				names[name], used[name] = true, true
				s.files = append(s.files, filepath.Join(dir, name))
			}
		}
		for i, places := range p.ImportPos {
			for _, at := range places {
				if used[filepath.Base(at.Filename)] {
					imports[i] = true
				}
			}
		}
		for _, name := range p.IgnoredGoFiles {
			if names[name] || !slices.Contains(keep, name) {
				continue
			}
			names[name] = true
			s.files = append(s.files, filepath.Join(dir, name))
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, i := range file.Imports {
				imports[strings.Trim(i.Path.Value, `"`)] = true
			}
		}
		f.addTestFiles(s, p, imports, func(name string) bool { return len(keep) > 0 && !names[name] })
		return nil
	}
	partial := true
	for _, overlay := range filepath.SplitList(f.overlay) {
		over := filepath.Join(overlay, path)
		if files, _ := filepath.Glob(filepath.Join(over, "*.go")); len(files) == 0 {
			continue
		}
		if err := read(over); err != nil {
			return err
		}
		list, _ := os.ReadFile(filepath.Join(over, "KEEP"))
		keep = strings.Fields(string(list))
		_, err := os.Stat(filepath.Join(over, "PARTIAL"))
		partial = err == nil || len(keep) > 0
		break
	}
	if partial {
		dir, err := f.dir(path)
		if err != nil {
			return err
		}
		if err := read(dir); err != nil {
			return err
		}
	}
	// The functions init of a package run in the order of its files, those of the tests last.
	slices.SortStableFunc(s.files, func(a, b string) int {
		a, b = filepath.Base(a), filepath.Base(b)
		if x, y := strings.HasSuffix(a, "_test.go"), strings.HasSuffix(b, "_test.go"); x != y {
			if x {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	for i := range imports {
		s.imports = append(s.imports, i)
	}
	sort.Strings(s.imports)
	for _, i := range s.imports {
		if err := f.add(i); err != nil {
			return err
		}
	}
	f.order = append(f.order, s)
	return nil
}

func newFinder(src, overlay, goos, goarch string) (*finder, error) {
	f := &finder{build: build.Default, src: src, overlay: overlay, modules: map[string]string{}, found: map[string]*source{}}
	f.build.GOOS, f.build.GOARCH, f.build.CgoEnabled = goos, goarch, false
	f.build.BuildTags = []string{"math_big_pure_go", "purego"}
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Path}}\t{{.Dir}}", "all")
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "GOWORK=off")
	cmd.Stderr = os.Stderr
	mods, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	for line := range strings.Lines(string(mods)) {
		if path, dir, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && dir != "" {
			f.modules[path] = dir
		}
	}
	cmd = exec.Command("go", "env", "GOROOT", "GOMODCACHE")
	cmd.Dir = src
	root, err := cmd.Output()
	f.build.GOROOT, f.cache, _ = strings.Cut(strings.TrimSpace(string(root)), "\n")
	return f, err
}

// load finds the packages that the given ones need for the target system and type-checks them. It
// does not look into the functions of skip, which Blood code replaces.
func load(o options, skip map[string]string, paths ...string) (*Program, error) {
	goarch := o.arch
	f, err := newFinder(o.src, o.overlay, o.os, goarch)
	if err != nil {
		return nil, err
	}
	if o.tests != "" {
		for _, path := range strings.Split(o.tests, ",") {
			f.tests = append(f.tests, modulePath+"/"+path)
		}
		if err := f.addTests(); err != nil {
			return nil, err
		}
	}
	for _, path := range append(paths, "runtime") { // which has the types of the runtime's errors
		if err := f.add(path); err != nil {
			return nil, err
		}
	}
	listed := f.order
	prog := &Program{Fset: token.NewFileSet(), Packages: map[string]*Package{}, ctx: types.NewContext(), local: newLocalTypes(), backward: map[*ast.RangeStmt]bool{}, goroot: f.build.GOROOT, modcache: f.cache}
	prog.Packages["unsafe"] = &Package{Path: "unsafe", Types: types.Unsafe}

	// Parsing is most of the work, so do it on every core.
	parsed := make([][]*ast.File, len(listed))
	errs := make([]error, len(listed))
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, p := range listed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			for _, path := range p.files {
				f, err := parser.ParseFile(prog.Fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
				if err != nil {
					errs[i] = err
					return
				}
				parsed[i] = append(parsed[i], f)
			}
		}()
	}
	wg.Wait()

	for i, p := range listed {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if p.path == testMain {
			f, err := parser.ParseFile(prog.Fset, "main.go", testProgram(prog, f.tests, o.without()), parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			parsed[i] = []*ast.File{f}
		}
		if err := renameWrapped(parsed[i]); err != nil {
			return nil, fmt.Errorf("%s: %w", p.path, err)
		}
		for _, file := range parsed[i] {
			for _, d := range file.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
					if _, ok := skip[shortPath(p.path)+"."+fn.Name.Name]; ok {
						fn.Body = nil
					}
				}
			}
		}
		pkg := &Package{Path: p.path, Files: parsed[i]}
		conf := types.Config{
			Importer:    importer{prog},
			Sizes:       types.SizesFor("gc", goarch),
			Context:     prog.ctx,
			FakeImportC: true,
			GoVersion:   "go1.27",
		}
		pkg.Info = &types.Info{
			Types:      map[ast.Expr]types.TypeAndValue{},
			Defs:       map[*ast.Ident]types.Object{},
			Uses:       map[*ast.Ident]types.Object{},
			Implicits:  map[ast.Node]types.Object{},
			Selections: map[*ast.SelectorExpr]*types.Selection{},
			Instances:  map[*ast.Ident]types.Instance{},
		}
		conf.Error = func(err error) {
			// Soft errors are unused imports, of a function in skip for example.
			if e, ok := err.(types.Error); !ok || !e.Soft {
				pkg.Errors = append(pkg.Errors, err)
			}
		}
		tp, err := conf.Check(p.path, prog.Fset, pkg.Files, pkg.Info)
		if err != nil && tp == nil {
			return nil, fmt.Errorf("%s: %w", p.path, err)
		}
		pkg.Types = tp
		prog.plainLoops(pkg)
		prog.Packages[p.path] = pkg
		prog.Order = append(prog.Order, pkg)
	}
	prog.sortInits()
	return prog, nil
}

// renameWrapped lets a function or method of the overlay take the place of an original one, and still call it. Its
// comment gives the original another name: //overlay:was name
func renameWrapped(files []*ast.File) error {
	names := map[string]string{}
	originals := map[string]*ast.FuncDecl{}
	for _, file := range files {
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				key := fn.Name.Name
				if fn.Recv != nil {
					key = types.ExprString(fn.Recv.List[0].Type) + "." + key
				}
				if name := directive(fn, "//overlay:was "); name != "" {
					names[key] = name
				} else {
					originals[key] = fn
				}
			}
		}
	}
	for from, to := range names {
		if originals[from] == nil {
			return fmt.Errorf("the overlay wraps %s, which is not there", from)
		}
		originals[from].Name.Name = to
	}
	return nil
}

func isModule(path string) bool {
	return path == modulePath || strings.HasPrefix(path, modulePath+"/")
}

type importer struct{ prog *Program }

func (i importer) Import(path string) (*types.Package, error) {
	if p := i.prog.Packages[path]; p != nil {
		return p.Types, nil
	}
	return nil, fmt.Errorf("package %s was not found", path)
}
