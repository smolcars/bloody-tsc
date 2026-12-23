package repo

import (
	"os"
	"path/filepath"
	"sync"
)

// A program in Blood doesn't know where its source was. It takes TSC_ROOT, or the closest folder with a go.mod
// above the current one: go test starts in the package's folder.
var rootPath = sync.OnceValue(func() string {
	if root := os.Getenv("TSC_ROOT"); root != "" {
		return root
	}
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			panic("could not find go.mod: set TSC_ROOT")
		}
		dir = up
	}
})

func RootPath() string {
	return rootPath()
}

var testDataPath = sync.OnceValue(func() string {
	return filepath.Join(rootPath(), "testdata")
})

func TestDataPath() string {
	return testDataPath()
}
