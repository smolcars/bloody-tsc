// Package bundled provides access to files bundled with TypeScript.
package bundled

import (
	"sync"
	"testing"

	"github.com/microsoft/TypeScript/tsc/internal/repo"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
	"github.com/microsoft/TypeScript/tsc/internal/vfs"
)

// Define the below here to consolidate documentation.

// Embedded is true if the bundled files are implemented through an embedded FS.
const Embedded = embedded

// WrapFS returns an FS which redirects embedded paths to the embedded file system.
// If the embedded file system is not available, it returns the original FS.
func WrapFS(fs vfs.FS) vfs.FS {
	return wrapFS(fs)
}

// LibPath returns the path to the directory containing the bundled lib.d.ts files.
// If embedding is not enabled, this is a path on disk, and must be accessed through
// a real OS filesystem.
func LibPath() tspath.RootedDirectoryPath {
	return tspath.RootedDirectoryPathFromNormalized(libPath())
}

var testingLibPath = sync.OnceValue(func() string {
	if !testing.Testing() {
		panic("bundled: TestingLibPath should only be called during tests")
	}
	// Go takes the place of this file, but a program in Blood may run on another machine than the one that translated it.
	return tspath.RootedDirectoryPathFromAbsolute(repo.RootPath()).ResolveDirectory("internal/bundled/libs").AsString()
})

// TestingLibPath returns the path to the source bundled libs directory.
// It's only valid to use in tests where the source code is available.
func TestingLibPath() string {
	return testingLibPath()
}
