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

// options are the flags of the command.
type options struct {
	src, overlay, os, arch, roots, skip, stays, out string
	tests, leaveOut                                 string
	report, lenient                                 bool
}

// without is the set of the tests to leave out.
func (o options) without() map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Split(o.leaveOut, ",") {
		set[name] = true
	}
	return set
}

func main() {
	var o options
	flag.StringVar(&o.src, "src", "", "directory with go.mod of the TypeScript module")
	flag.StringVar(&o.overlay, "overlay", "", "directory with Go packages that replace others, by import path")
	flag.StringVar(&o.os, "os", "linux", "target system")
	flag.StringVar(&o.arch, "arch", "mips64le", "target processor. For the default, Go's library has almost no assembly")
	flag.StringVar(&o.roots, "roots", "cmd/tsc.main", "functions to start from, separated by commas; pkg.* takes all exported ones")
	flag.StringVar(&o.skip, "skip", "", "file with the functions that Blood code replaces, one per line: name = blood name")
	flag.StringVar(&o.stays, "stays", "", "file that says what Go keeps on the stack, see escape.go")
	flag.StringVar(&o.out, "out", "", "directory for the Blood files. Everything in it is deleted first")
	flag.StringVar(&o.tests, "tests", "", "packages, separated by commas: write a program that runs their tests, instead of -roots")
	flag.StringVar(&o.leaveOut, "without", "", "tests to leave out, separated by commas")
	flag.BoolVar(&o.report, "report", false, "print what the roots reach")
	flag.BoolVar(&o.lenient, "lenient", false, "succeed although parts of the program could not be translated")
	flag.Parse()
	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "go2blood:", err)
		os.Exit(1)
	}
}

func run(o options) error {
	start := time.Now()
	if o.tests != "" {
		o.roots = strings.TrimPrefix(testMain, modulePath+"/") + ".main"
	}
	patterns := []string{}
	for _, root := range strings.Split(o.roots, ",") {
		patterns = append(patterns, modulePath+"/"+root[:strings.LastIndexByte(root, '.')])
	}
	skip := map[string]string{}
	if o.skip != "" {
		text, err := os.ReadFile(o.skip)
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(text)) {
			line, _, _ = strings.Cut(line, "#")
			name, to, _ := strings.Cut(line, "=")
			if name = strings.TrimSpace(name); name != "" {
				skip[name] = strings.TrimSpace(to)
			}
		}
	}
	prog, err := load(o, skip, patterns...)
	if err != nil {
		return err
	}
	if o.stays != "" {
		if prog.stays, err = loadStays(o.stays, o.src, prog.goroot, prog.modcache); err != nil {
			return err
		}
	}
	loaded := time.Now()
	reach := newReach(prog, skip)
	for _, root := range strings.Split(o.roots, ",") {
		if err := reach.root(root); err != nil {
			return err
		}
	}
	reached := time.Now()
	if o.report {
		printReport(reach)
	}
	if o.out != "" {
		t := newTranslator(prog, reach)
		if err := t.run(o.out); err != nil {
			return err
		}
		if n := t.printProblems(); n > 0 && !o.lenient {
			return fmt.Errorf("%d problems", n)
		}
	}
	round := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
	fmt.Fprintf(os.Stderr, "loaded in %v, reached in %v, translated in %v\n", round(loaded.Sub(start)), round(reached.Sub(loaded)), round(time.Since(reached)))
	return nil
}

// printProblems lists what makes the output differ from the Go program, and says how many such places there are.
func (t *Translator) printProblems() int {
	list, total := []string{}, 0
	for p, n := range t.problems {
		list = append(list, p)
		total += n
	}
	sort.Strings(list)
	for _, p := range list {
		fmt.Fprintf(os.Stderr, "%4d  %s\n", t.problems[p], p)
	}
	used := map[*Package]bool{}
	for _, f := range t.reach.FuncOrder {
		used[f.Pkg] = true
	}
	for _, v := range t.reach.Vars {
		used[v.Pkg] = true
	}
	for _, p := range t.prog.Order {
		if used[p] {
			for _, err := range p.Errors {
				fmt.Fprintln(os.Stderr, "      type error:", err)
			}
			total += len(p.Errors)
		}
	}
	if t.unaligned > 0 {
		fmt.Fprintf(os.Stderr, "%4d  addresses may not be a multiple of 8: where one is not, the program panics\n", t.unaligned)
	}
	return total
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
	fmt.Printf("\n%d functions without a body\n", len(r.Natives))
	for _, name := range r.sortedNatives() {
		fmt.Printf("%5d  %s\n", r.Natives[name], name)
	}
}
