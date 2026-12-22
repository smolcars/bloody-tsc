// Command go2blood translates the Go source of the TypeScript compiler to Blood.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

func main() {
	src := flag.String("src", "", "directory with go.mod of the TypeScript module")
	goos := flag.String("os", "linux", "target system")
	goarch := flag.String("arch", "amd64", "target processor")
	roots := flag.String("roots", "cmd/tsc.main", "functions to start from, separated by commas")
	skipFile := flag.String("skip", "", "file with the functions that Blood code replaces, one per line")
	report := flag.Bool("report", false, "print what the roots reach instead of translating")
	flag.Parse()
	if err := run(*src, *goos, *goarch, *roots, *skipFile, *report); err != nil {
		fmt.Fprintln(os.Stderr, "go2blood:", err)
		os.Exit(1)
	}
}

func run(src, goos, goarch, roots, skipFile string, report bool) error {
	start := time.Now()
	patterns := []string{}
	for _, root := range strings.Split(roots, ",") {
		patterns = append(patterns, "./"+root[:strings.LastIndexByte(root, '.')])
	}
	prog, err := load(src, goos, goarch, patterns...)
	if err != nil {
		return err
	}
	loaded := time.Now()
	skip := map[string]bool{}
	if skipFile != "" {
		text, err := os.ReadFile(skipFile)
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(text)) {
			line, _, _ = strings.Cut(line, "#")
			if line = strings.TrimSpace(line); line != "" {
				skip[line] = true
			}
		}
	}
	reach := newReach(prog, skip)
	for _, root := range strings.Split(roots, ",") {
		if err := reach.root(root); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "loaded in %v, reached in %v\n", loaded.Sub(start).Round(time.Millisecond), time.Since(loaded).Round(time.Millisecond))
	if report {
		printReport(reach)
	}
	return nil
}

func printReport(r *Reach) {
	type count struct{ funcs, lines int }
	perPkg := map[string]*count{}
	seen := map[any]bool{}
	total := count{}
	for _, f := range r.FuncOrder {
		c := perPkg[f.Pkg.Path]
		if c == nil {
			c = &count{}
			perPkg[f.Pkg.Path] = c
		}
		c.funcs++
		total.funcs++
		if !seen[f.Decl] {
			seen[f.Decl] = true
			lines := r.prog.Fset.Position(f.Decl.End()).Line - r.prog.Fset.Position(f.Decl.Pos()).Line + 1
			c.lines += lines
			total.lines += lines
		}
	}
	names := []string{}
	for name := range perPkg {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return perPkg[names[i]].lines > perPkg[names[j]].lines })
	fmt.Printf("%7d functions %7d lines  total, %d package variables\n", total.funcs, total.lines, len(r.Vars))
	for _, name := range names {
		fmt.Printf("%7d functions %7d lines  %s\n", perPkg[name].funcs, perPkg[name].lines, strings.TrimPrefix(name, modulePath+"/"))
	}
	fmt.Printf("\n%d functions and variables outside of the module\n", len(r.Externs))
	for _, name := range r.sortedExterns() {
		fmt.Printf("%5d  %s\n", r.Externs[name], name)
	}
}
