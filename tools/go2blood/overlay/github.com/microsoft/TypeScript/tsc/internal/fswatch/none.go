package fswatch

// There is no way to watch files yet: Default().Available() is false, and watching returns an error.

func walkDir(dir string, recursive bool, fn func(path string, isDir bool) error) error {
	return walkDirGeneric(dir, recursive, fn)
}
