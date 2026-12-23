// Open directories and files: used by several goroutines, from another current directory, and closed.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

func main() {
	dir, err := os.MkdirTemp("", "dir1")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	show := func(args ...any) { fmt.Print(strings.ReplaceAll(fmt.Sprintln(args...), dir, "DIR")) }
	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	for i := range 150 {
		os.WriteFile(filepath.Join(sub, fmt.Sprint("file", i)), []byte("x"), 0o644)
	}

	// Each name goes to one of the goroutines.
	f, _ := os.Open(sub)
	var mu sync.Mutex
	var names []string
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for {
				list, err := f.ReadDir(1)
				if err != nil {
					return
				}
				mu.Lock()
				names = append(names, list[0].Name())
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	sort.Strings(names)
	unique := 0
	for i, name := range names {
		if i == 0 || names[i-1] != name {
			unique++
		}
	}
	show(len(names), unique)
	list, err := f.ReadDir(1)
	show(len(list), err == io.EOF)
	// From the start again
	pos, err := f.Seek(0, io.SeekStart)
	show(pos, err)
	again, err := f.Readdirnames(-1)
	show(len(again), err, f.Close())
	_, err = f.Readdirnames(-1)
	show(err, errors.Is(err, os.ErrClosed))

	// The open directory counts, not its name.
	orig, _ := os.Getwd()
	os.Chdir(dir)
	d, _ := os.Open("sub")
	os.Chdir(orig)
	again, err = d.Readdirnames(-1)
	show(len(again), err)
	info, err := d.Stat()
	show(info.Name(), info.IsDir(), err, d.Close())

	file := filepath.Join(dir, "file")
	os.WriteFile(file, []byte("hello"), 0o644)
	f, _ = os.Open(file)
	_, err = f.ReadDir(-1)
	show(err)
	info, err = f.Stat()
	show(info.Size(), err, f.Close())
	_, err = f.Stat()
	show(err, errors.Is(err, os.ErrClosed))
	_, err = f.Seek(0, io.SeekStart)
	show(err)
	show(f.Close())
}
