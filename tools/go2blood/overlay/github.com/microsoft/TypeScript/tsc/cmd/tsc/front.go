package main

import (
	"context"
	"os"
	"slices"

	"github.com/microsoft/TypeScript/tsc/internal/lsp"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/front"
	"github.com/microsoft/TypeScript/tsc/internal/osutil"
)

// runLSP starts the language server behind a front, which replaces it when it is too large.
//
//overlay:was serveLSP
func runLSP(ctx context.Context, args []string) int {
	os.Stdout.Direct()
	if !lsp.HasFront() && slices.Contains(args, "--stdio") {
		if status, ok := front.Run(ctx, osutil.Args()[1:], stdioStdin, os.Stdout); ok {
			return status
		}
	}
	return serveLSP(ctx, args)
}
