package main

import (
	"context"
	"fmt"
	"os"
)

func runLSP(ctx context.Context, args []string) int {
	fmt.Fprintln(os.Stderr, "The language server is not part of this program.")
	return 1
}
