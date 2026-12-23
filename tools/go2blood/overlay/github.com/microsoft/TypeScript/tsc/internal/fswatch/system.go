package fswatch

import (
	"os"
	"runtime"
	"slices"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// One program is for all systems, so the ways to watch of the others are turned off here. This runs
// after inotify_linux.go and kqueue.go have set theirs. Go prefers fanotify on Linux and FSEvents on
// macOS, which are not here.
func init() {
	if runtime.GOOS != "linux" {
		inotifyWatcher.factory = nil
	}
	if runtime.GOOS != "darwin" {
		kqueueWatcher.factory = nil
	}
	if runtime.GOOS == "windows" {
		windowsWatcher.factory = func() watcherImpl { return newWindowsBackend() }
	}
}

// findSubscriptionsLocked leaves out watches that are not recursive when something changes inside of a
// directory below theirs. Go tells them that the directory changed, only with kqueue, and tsc then builds
// everything again: the root of a project is watched like this, next to its src.
//
//overlay:was allSubscriptionsLocked
func (b *kqueueBackend) findSubscriptionsLocked(path string) []*kqueueSubscription {
	return slices.DeleteFunc(b.allSubscriptionsLocked(path), func(s *kqueueSubscription) bool {
		entry := s.entries[path]
		return !s.dirWatch.recursive && path != s.dirWatch.dir && entry != nil && entry.isDir
	})
}

func walkDir(dir string, recursive bool, fn func(path string, isDir bool) error) error {
	return walkDirGeneric(dir, recursive, fn)
}

// Apple's own comparison of names is not here. strings.EqualFold takes its place, which does not see
// that ß is ss, for example.
const nativePathFolding = false

func foldNativePath(string) string { panic("fswatch: no native path folding") }

// canonicalizePath: macOS finds a file by the composed and the decomposed form of its name.
func canonicalizePath(p string) string {
	if runtime.GOOS == "darwin" {
		return norm.NFC.String(p)
	}
	return p
}

func (w *watcher) pathComparer(dir string) (pathComparer, error) {
	c, err := PathComparerForPath(dir)
	return c.comparer, err
}

//blood:rt.native.ignores_case
func ignoresCase(path string) int

func PathComparerForPath(path string) (PathComparer, error) {
	r := ignoresCase(path) // always 0 on Linux and Windows, as in Go
	if r < 0 {
		return PathComparer{}, &os.PathError{Op: "pathconf", Path: path, Err: syscall.Errno(-r)}
	}
	return PathComparer{comparer: pathComparer{ignoreCase: r == 1}}, nil
}
