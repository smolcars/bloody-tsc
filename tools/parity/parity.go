// Package parity runs parts of the compiler and gives the result as text. It is built with Go and
// translated to Blood, and the two must give the same text. See tools/parity.sh.
package parity

import (
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/internal/ast"
	"github.com/microsoft/TypeScript/tsc/internal/core"
	"github.com/microsoft/TypeScript/tsc/internal/parser"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

type dump struct {
	b       strings.Builder
	verbose bool
	hash    uint64
	nodes   int
}

func (d *dump) num(n int) {
	if d.verbose {
		d.b.WriteByte(' ')
		d.b.WriteString(strconv.Itoa(n))
	}
	d.hash = (d.hash ^ uint64(n)) * 1099511628211
}

func (d *dump) text(s string) {
	if d.verbose {
		d.b.WriteByte(' ')
		d.b.WriteString(strconv.Quote(s))
	}
	for i := range len(s) {
		d.hash = (d.hash ^ uint64(s[i])) * 1099511628211
	}
}

func (d *dump) node(n *ast.Node, depth int) {
	d.nodes++
	if d.verbose {
		d.b.WriteByte('\n')
		for range depth {
			d.b.WriteString("  ")
		}
	}
	d.num(int(n.Kind))
	d.num(n.Pos())
	d.num(n.End())
	d.num(int(n.Flags))
	switch {
	case n.Kind == ast.KindJsxText:
		d.text(n.AsJsxText().Text)
	case ast.IsIdentifier(n), ast.IsPrivateIdentifier(n), ast.IsLiteralExpression(n), n.Kind == ast.KindTemplateHead,
		n.Kind == ast.KindTemplateMiddle, n.Kind == ast.KindTemplateTail:
		d.text(n.Text())
	}
	n.ForEachChild(func(child *ast.Node) bool {
		d.node(child, depth+1)
		return false
	})
}

func (d *dump) diagnostics(list []*ast.Diagnostic) {
	for _, x := range list {
		if d.verbose {
			d.b.WriteString("\nerror")
		}
		d.num(int(x.Code()))
		d.num(x.Pos())
		d.num(x.Len())
		d.text(x.String())
	}
}

// Parse parses a file and gives the number of nodes and errors and a hash of them, or all of them.
func Parse(name string, text string, verbose bool) string {
	path := tspath.RootedFilePath(name)
	d := &dump{verbose: verbose, hash: 14695981039346656037}
	file := parser.ParseSourceFile(ast.SourceFileParseOptions{FileName: path, PathKey: tspath.PathKey(name)}, text, core.EnsureScriptKindFromFileName(path))
	d.node(file.AsNode(), 0)
	errors := file.Diagnostics()
	d.diagnostics(errors)
	d.diagnostics(file.JSDiagnostics())
	d.diagnostics(file.JSDocDiagnostics())
	if verbose {
		d.b.WriteByte('\n')
	}
	return d.b.String() + strconv.Itoa(d.nodes) + " nodes, " + strconv.Itoa(len(errors)) + " errors, " + strconv.FormatUint(d.hash, 16)
}
