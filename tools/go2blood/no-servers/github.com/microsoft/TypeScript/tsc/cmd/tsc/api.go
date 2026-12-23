package main

import (
	"context"
	"fmt"
	"os"
)

func runAPI(ctx context.Context, args []string) int {
	fmt.Fprintln(os.Stderr, "The API server is not part of this program.")
	return 1
}
