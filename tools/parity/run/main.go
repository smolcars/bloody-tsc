// Runs the Go build of package parity. The first argument is a file with the names of the files to
// parse; with a second argument all nodes are written.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/microsoft/TypeScript/tsc/internal/parity"
)

func main() {
	list, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for _, name := range strings.Fields(string(list)) {
		text, err := os.ReadFile(name)
		if err != nil {
			panic(err)
		}
		fmt.Fprintln(out, name, parity.Parse(name, string(text), len(os.Args) > 2))
	}
}
