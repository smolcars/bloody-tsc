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

// newProgram makes a program of one file.
func newProgram(name string, text string, options *core.CompilerOptions) (*compiler.Program, *ast.SourceFile) {
	name = "/src/" + name[strings.LastIndexByte(name, '/')+1:]
	fs := bundled.WrapFS(&oneFile{name, text})
	host := &libHost{compiler.NewCompilerHost(fs, tspath.RootedDirectoryPath(bundled.LibPath()), nil, nil, nil)}
	config := tsoptions.NewParsedCommandLine(options, []tspath.RootedFilePath{tspath.RootedFilePath(name)}, nil, "/src", tspath.CaseSensitive)
	program, err := compiler.NewProgram(context.Background(), compiler.ProgramOptions{
		ProgramConfig: compiler.ProgramConfig{Config: config, SingleThreaded: core.TSTrue},
		ProgramHosts:  compiler.ProgramHosts{Host: host},
	})
	if err != nil {
		panic(err)
	}
	return program, program.GetSourceFile(tspath.RootedFilePath(name))
}

// Check type-checks a program of one file and gives its errors.
func Check(name string, text string, verbose bool) string {
	ctx := context.Background()
	program, file := newProgram(name, text, &core.CompilerOptions{
		Target: core.ScriptTargetESNext, Module: core.ModuleKindESNext, Jsx: core.JsxEmitPreserve, AllowJs: core.TSTrue, CheckJs: core.TSTrue,
		Declaration: core.TSTrue, NoUnusedLocals: core.TSTrue, ExperimentalDecorators: core.TSTrue,
	})
	d := &dump{verbose: verbose}
	n := 0
	for _, list := range [][]*ast.Diagnostic{program.GetSyntacticDiagnostics(ctx, nil), program.GetProgramDiagnostics(), program.GetGlobalDiagnostics(ctx), program.GetSemanticDiagnostics(ctx, file)} {
		n += len(list)
		d.diagnostics(list)
	}
	if verbose {
		return d.b.String()
	}
	return fmt.Sprintf("%d errors, %s", n, strconv.FormatUint(d.hash, 16))
}

// Emit compiles a file to an old and to a new version of JavaScript, with declarations and source maps.
func Emit(name string, text string, verbose bool) string {
	d := &dump{verbose: verbose}
	files := 0
	for _, options := range []*core.CompilerOptions{
		{Target: core.ScriptTargetES2015, Module: core.ModuleKindCommonJS, Jsx: core.JsxEmitReact, ExperimentalDecorators: core.TSTrue, EmitDecoratorMetadata: core.TSTrue},
		{Target: core.ScriptTargetESNext, Module: core.ModuleKindESNext, Jsx: core.JsxEmitReactJSX, RemoveComments: core.TSTrue},
	} {
		options.AllowJs, options.Declaration, options.OutDir = core.TSTrue, core.TSTrue, "/out"
		program, _ := newProgram(name, text, options)
		program.Emit(context.Background(), compiler.EmitOptions{WriteFile: func(fileName tspath.RootedFilePath, text string, data *compiler.WriteFileData) error {
			files++
			d.text(string(fileName))
			if d.verbose {
				d.b.WriteString("\n" + text)
			}
			d.text(text)
			return nil
		}})
	}
	if verbose {
		return d.b.String()
	}
	return fmt.Sprintf("%d files, %s", files, strconv.FormatUint(d.hash, 16))
}

// manyFiles is a file system in memory.
type manyFiles struct {
	oneFile
	files map[string]string
	dirs  map[string]*vfs.Entries
}

func (f *manyFiles) FileExists(path tspath.RootedFilePath) bool {
	_, ok := f.files[string(path)]
	return ok
}

func (f *manyFiles) ReadFile(path tspath.RootedFilePath) (string, bool) {
	text, ok := f.files[string(path)]
	return text, ok
}

func (f *manyFiles) DirectoryExists(path tspath.RootedDirectoryPath) bool {
	return f.dirs[string(path)] != nil
}

func (f *manyFiles) GetAccessibleEntries(path tspath.RootedDirectoryPath) vfs.Entries {
	if d := f.dirs[string(path)]; d != nil {
		return *d
	}
	return vfs.Entries{}
}

// Project type-checks all files as one program, with one thread or with many, and gives the errors.
func Project(names []string, texts []string, threads bool, verbose bool) string {
	files := &manyFiles{files: map[string]string{}, dirs: map[string]*vfs.Entries{}}
	roots := []tspath.RootedFilePath{}
	for i, name := range names {
		files.files[name] = texts[i]
		roots = append(roots, tspath.RootedFilePath(name))
		for at := name; at != ""; {
			slash := strings.LastIndexByte(at, '/')
			dir, base := at[:slash], at[slash+1:]
			known := files.dirs[dir] != nil
			if !known {
				files.dirs[dir] = &vfs.Entries{}
			}
			if at == name {
				files.dirs[dir].Files = append(files.dirs[dir].Files, base)
			} else {
				files.dirs[dir].Directories = append(files.dirs[dir].Directories, base)
			}
			if known {
				break
			}
			at = dir
		}
	}
	options := &core.CompilerOptions{
		Target: core.ScriptTargetES2020, Module: core.ModuleKindNodeNext, Strict: core.TSTrue, NoEmit: core.TSTrue, SkipLibCheck: core.TSFalse,
		NoUnusedLocals: core.TSTrue, NoUnusedParameters: core.TSTrue,
	}
	host := compiler.NewCompilerHost(bundled.WrapFS(files), tspath.RootedDirectoryPath(bundled.LibPath()), nil, nil, nil)
	single := core.TSTrue
	if threads {
		single = core.TSFalse
	}
	ctx := context.Background()
	program, err := compiler.NewProgram(ctx, compiler.ProgramOptions{
		ProgramConfig: compiler.ProgramConfig{Config: tsoptions.NewParsedCommandLine(options, roots, nil, "/", tspath.CaseSensitive), SingleThreaded: single},
		ProgramHosts:  compiler.ProgramHosts{Host: host},
	})
	if err != nil {
		panic(err)
	}
	d := &dump{verbose: verbose}
	n := 0
	for _, list := range [][]*ast.Diagnostic{program.GetSyntacticDiagnostics(ctx, nil), program.GetProgramDiagnostics(), program.GetGlobalDiagnostics(ctx), program.GetSemanticDiagnostics(ctx, nil)} {
		n += len(list)
		for _, x := range list {
			if x.File() != nil {
				d.text(string(x.File().FileName()))
			}
		}
		d.diagnostics(list)
	}
	return d.b.String() + fmt.Sprintf("%d files, %d errors, %s", len(program.GetSourceFiles()), n, strconv.FormatUint(d.hash, 16))
}
