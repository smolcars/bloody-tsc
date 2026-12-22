// Runs the Go build of package parity: parse, check, emit, project or project-threads, a file with a list of files, and "all" to write
// everything and not only a hash.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/microsoft/TypeScript/tsc/internal/parity"
)

func main() {
	list, err := os.ReadFile(os.Args[2])
	if err != nil {
		panic(err)
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	if mode, ok := strings.CutPrefix(os.Args[1], "project"); ok {
		names, texts := strings.Fields(string(list)), []string{}
		for _, name := range names {
			text, err := os.ReadFile(name)
			if err != nil {
				panic(err)
			}
			texts = append(texts, string(text))
		}
		fmt.Fprintln(out, parity.Project(names, texts, mode == "-threads", len(os.Args) > 3))
		return
	}
	run := map[string]func(name string, text string, verbose bool) string{"parse": parity.Parse, "check": parity.Check, "emit": parity.Emit}[os.Args[1]]
	for _, name := range strings.Fields(string(list)) {
		text, err := os.ReadFile(name)
		if err != nil {
			panic(err)
		}
		fmt.Fprintln(out, name, run(name, string(text), len(os.Args) > 3))
	}
}
