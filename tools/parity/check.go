package parity

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/ast"
	"github.com/microsoft/TypeScript/tsc/internal/bundled"
	"github.com/microsoft/TypeScript/tsc/internal/compiler"
	"github.com/microsoft/TypeScript/tsc/internal/core"
	"github.com/microsoft/TypeScript/tsc/internal/tsoptions"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
	"github.com/microsoft/TypeScript/tsc/internal/vfs"
)

// oneFile is a file system with one file.
type oneFile struct {
	name string
	text string
}

func (f *oneFile) CaseSensitivity() tspath.CaseSensitivity           { return tspath.CaseSensitive }
func (f *oneFile) FileExists(path tspath.RootedFilePath) bool        { return string(path) == f.name }
func (f *oneFile) WriteFile(tspath.RootedFilePath, string) error     { panic("write") }
func (f *oneFile) AppendFile(tspath.RootedFilePath, string) error    { panic("append") }
func (f *oneFile) Remove(tspath.RootedPath) error                    { panic("remove") }
func (f *oneFile) Stat(tspath.RootedPath) vfs.FileInfo               { return nil }
func (f *oneFile) Realpath(path tspath.RootedPath) tspath.RootedPath { return path }
func (f *oneFile) Chtimes(tspath.RootedPath, time.Time, time.Time) error {
	panic("chtimes")
}
func (f *oneFile) ReadFile(path tspath.RootedFilePath) (string, bool) {
	return f.text, string(path) == f.name
}
func (f *oneFile) DirectoryExists(path tspath.RootedDirectoryPath) bool {
	return strings.HasPrefix(f.name, string(path)+"/")
}
func (f *oneFile) GetAccessibleEntries(path tspath.RootedDirectoryPath) vfs.Entries {
	rest, ok := strings.CutPrefix(f.name, string(path)+"/")
	if !ok || strings.Contains(rest, "/") {
		return vfs.Entries{}
	}
	return vfs.Entries{Files: []string{rest}}
}

// libHost parses each library file once.
type libHost struct{ compiler.CompilerHost }

var libs = map[string]*ast.SourceFile{}

func (h *libHost) GetSourceFile(opts ast.SourceFileParseOptions) *ast.SourceFile {
	name := string(opts.FileName)
	if !bundled.IsBundled(name) {
		return h.CompilerHost.GetSourceFile(opts)
	}
	if libs[name] == nil {
		libs[name] = h.CompilerHost.GetSourceFile(opts)
	}
	return libs[name]
}

// Check type-checks a program of one file and gives its errors.
func Check(name string, text string, verbose bool) string {
	name = "/src/" + name[strings.LastIndexByte(name, '/')+1:]
	fs := bundled.WrapFS(&oneFile{name, text})
	host := &libHost{compiler.NewCompilerHost(fs, tspath.RootedDirectoryPath(bundled.LibPath()), nil, nil, nil)}
	options := &core.CompilerOptions{
		Target: core.ScriptTargetESNext, Module: core.ModuleKindESNext, Jsx: core.JsxEmitPreserve, AllowJs: core.TSTrue, CheckJs: core.TSTrue,
		Declaration: core.TSTrue, NoUnusedLocals: core.TSTrue, ExperimentalDecorators: core.TSTrue,
	}
	config := tsoptions.NewParsedCommandLine(options, []tspath.RootedFilePath{tspath.RootedFilePath(name)}, nil, "/src", tspath.CaseSensitive)
	ctx := context.Background()
	program, err := compiler.NewProgram(ctx, compiler.ProgramOptions{
		ProgramConfig: compiler.ProgramConfig{Config: config, SingleThreaded: core.TSTrue},
		ProgramHosts:  compiler.ProgramHosts{Host: host},
	})
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	d := &dump{verbose: true}
	list := program.GetSyntacticDiagnostics(ctx, nil)
	n := len(list)
	d.diagnostics(list)
	for _, list := range [][]*ast.Diagnostic{program.GetProgramDiagnostics(), program.GetGlobalDiagnostics(ctx), program.GetSemanticDiagnostics(ctx, program.GetSourceFile(tspath.RootedFilePath(name)))} {
		n += len(list)
		d.diagnostics(list)
	}
	if verbose {
		return d.b.String() + "\n" + b.String()
	}
	return fmt.Sprintf("%d errors, %s", n, strconv.FormatUint(d.hash, 16))
}
