// Runs the Go build of package parity: parse|check, a file with a list of files, and "all" to write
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
	run := parity.Parse
	if os.Args[1] == "check" {
		run = parity.Check
	}
	for _, name := range strings.Fields(string(list)) {
		text, err := os.ReadFile(name)
		if err != nil {
			panic(err)
		}
		fmt.Fprintln(out, name, run(name, string(text), len(os.Args) > 3))
	}
}
