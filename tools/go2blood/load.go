package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const modulePath = "github.com/microsoft/TypeScript/tsc"

// Package is one type-checked Go package. Only packages of the module have syntax and info.
type Package struct {
	Path   string
	Types  *types.Package
	Files  []*ast.File
	Info   *types.Info
	Module bool // part of the TypeScript module: its bodies are translated
}

type listedPackage struct {
	Dir        string
	ImportPath string
	Name       string
	GoFiles    []string
	CgoFiles   []string
	Imports    []string
	ImportMap  map[string]string
	Error      *struct{ Err string }
}

// Program is the loaded source and everything reached from the roots.
type Program struct {
	Fset     *token.FileSet
	Packages map[string]*Package
	Order    []*Package // dependencies first
	ctx      *types.Context
}

// load lists the packages that the patterns need for the target system and type-checks them.
func load(dir, goos, goarch string, patterns ...string) (*Program, error) {
	cmd := exec.Command("go", append([]string{"list", "-deps", "-json=Dir,ImportPath,Name,GoFiles,CgoFiles,Imports,ImportMap,Error"}, patterns...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	var listed []*listedPackage
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		p := new(listedPackage)
		if err := dec.Decode(p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		if p.Error != nil {
			return nil, fmt.Errorf("%s: %s", p.ImportPath, p.Error.Err)
		}
		listed = append(listed, p)
	}

	prog := &Program{Fset: token.NewFileSet(), Packages: map[string]*Package{}, ctx: types.NewContext()}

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
			mode := parser.SkipObjectResolution
			if isModule(p.ImportPath) {
				mode |= parser.ParseComments
			}
			for _, name := range p.GoFiles {
				f, err := parser.ParseFile(prog.Fset, filepath.Join(p.Dir, name), nil, mode)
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
		if p.ImportPath == "unsafe" {
			prog.Packages["unsafe"] = &Package{Path: "unsafe", Types: types.Unsafe}
			continue
		}
		pkg := &Package{Path: p.ImportPath, Files: parsed[i], Module: isModule(p.ImportPath)}
		conf := types.Config{
			Importer:         importer{prog, p.ImportMap},
			IgnoreFuncBodies: !pkg.Module,
			Sizes:            types.SizesFor("gc", goarch),
			Context:          prog.ctx,
			FakeImportC:      true,
			GoVersion:        "go1.27",
		}
		if !pkg.Module {
			conf.Error = func(error) {} // assembly stubs and the like: only the API matters
		} else {
			pkg.Info = &types.Info{
				Types:        map[ast.Expr]types.TypeAndValue{},
				Defs:         map[*ast.Ident]types.Object{},
				Uses:         map[*ast.Ident]types.Object{},
				Implicits:    map[ast.Node]types.Object{},
				Selections:   map[*ast.SelectorExpr]*types.Selection{},
				Instances:    map[*ast.Ident]types.Instance{},
				Scopes:       map[ast.Node]*types.Scope{},
				FileVersions: map[*ast.File]string{},
			}
		}
		tp, err := conf.Check(p.ImportPath, prog.Fset, pkg.Files, pkg.Info)
		if err != nil && pkg.Module {
			return nil, fmt.Errorf("%s: %w", p.ImportPath, err)
		}
		pkg.Types = tp
		prog.Packages[p.ImportPath] = pkg
		prog.Order = append(prog.Order, pkg)
	}
	return prog, nil
}

func isModule(path string) bool {
	return path == modulePath || strings.HasPrefix(path, modulePath+"/")
}

type importer struct {
	prog  *Program
	remap map[string]string
}

func (i importer) Import(path string) (*types.Package, error) {
	if to, ok := i.remap[path]; ok {
		path = to
	}
	if p := i.prog.Packages[path]; p != nil {
		return p.Types, nil
	}
	return nil, fmt.Errorf("package %s was not listed", path)
}
