package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// What both programs print must not have the name of the temporary directory.
func show(dir string, args ...any) {
	for _, a := range args {
		switch a := a.(type) {
		case string:
			print(strings.ReplaceAll(a, dir, "DIR"), " ")
		case bool:
			print(a, " ")
		case int:
			print(a, " ")
		case int64:
			print(a, " ")
		case nil:
			print("nil ")
		case error:
			print(strings.ReplaceAll(a.Error(), dir, "DIR"), " ")
		case fs.FileMode:
			print(a.String(), " ")
		default:
			print("? ")
		}
	}
	println()
}

func testOS() {
	dir, err := os.MkdirTemp("", "ostest-*-x")
	if err != nil {
		println(err.Error())
		return
	}
	defer os.RemoveAll(dir)
	at := func(name string) string { return filepath.Join(dir, name) }
	say := func(args ...any) { show(dir, args...) }
	say(strings.HasSuffix(dir, "-x"), filepath.Dir(at("a")), filepath.Base(at("a")))

	// Files
	say(os.WriteFile(at("a.txt"), []byte("hello\nworld\n"), 0o640))
	b, err := os.ReadFile(at("a.txt"))
	say(string(b), err)
	b, err = os.ReadFile(at("none"))
	say(len(b), err, os.IsNotExist(err), errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOENT))
	_, err = os.ReadFile(dir)
	say(err)
	say(os.WriteFile(at("none/b"), nil, 0o644))
	f, err := os.OpenFile(at("a.txt"), os.O_RDWR|os.O_APPEND, 0)
	say(err)
	n, err := f.WriteString("more")
	say(n, err)
	off, err := f.Seek(6, io.SeekStart)
	say(off, err)
	buf := make([]byte, 5)
	n, err = f.Read(buf)
	say(n, err, string(buf))
	rest, err := io.ReadAll(f)
	say(string(rest), err)
	n, err = f.Read(buf)
	say(n, err)
	info, err := f.Stat()
	say(info.Name(), info.Size(), info.Mode(), info.IsDir(), err, time.Since(info.ModTime()) < time.Minute)
	say(f.Close(), f.Close())
	_, err = f.Write(buf)
	say(err, errors.Is(err, os.ErrClosed), f.Name())
	_, err = os.OpenFile(at("a.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	say(err, os.IsExist(err))
	var nobody *os.File
	_, err = nobody.Read(buf)
	say(err)
	b, err = os.ReadFile("/proc/self/cmdline")
	say(len(b) > 0, err)

	// Directories
	say(os.Mkdir(at("sub"), 0o755), os.Mkdir(at("sub"), 0o755), os.MkdirAll(at("sub/x/y"), 0o755), os.MkdirAll(at("a.txt/z"), 0o755))
	for _, name := range []string{"sub/c", "sub/b.ts", "sub/a", "sub/é", "sub/.hidden", "sub/x/1", "sub/x/y/2"} {
		os.WriteFile(at(name), []byte(name), 0o600)
	}
	entries, err := os.ReadDir(at("sub"))
	for _, e := range entries {
		i, err := e.Info()
		say(e.Name(), e.IsDir(), e.Type(), i.Mode(), e.IsDir() || i.Size() > 0, err)
	}
	say(err)
	_, err = os.ReadDir(at("a.txt"))
	say(err)
	_, err = os.ReadDir(at("none"))
	say(err)
	d, _ := os.Open(at("sub/x"))
	names, err := d.Readdirnames(1)
	say(len(names), err)
	names, err = d.Readdirnames(5)
	say(len(names), err)
	names, err = d.Readdirnames(5)
	say(len(names), err)
	d.Close()
	say(filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		say("walk", path, d.IsDir(), err)
		if d.Name() == "y" {
			return filepath.SkipDir
		}
		return nil
	}))
	matches, err := filepath.Glob(at("sub/*.ts"))
	say(len(matches), matches[0], err)

	// Links
	say(os.Symlink("sub", at("link")), os.Symlink("nowhere", at("broken")), os.Symlink("loop", at("loop")))
	info, err = os.Lstat(at("link"))
	say(info.Mode()&fs.ModeSymlink != 0, info.IsDir(), err)
	info, err = os.Stat(at("link"))
	say(info.Mode(), info.Name(), err)
	other, _ := os.Stat(at("sub"))
	say(os.SameFile(info, other), os.SameFile(info, nil))
	target, err := os.Readlink(at("link"))
	say(target, err)
	_, err = os.Readlink(at("a.txt"))
	say(err)
	for _, name := range []string{"link/x/../b.ts", "broken", "loop", "a.txt/b", "sub/x"} {
		p, err := filepath.EvalSymlinks(at(name))
		if _, rest, ok := strings.Cut(p, "ostest-"); ok {
			p = rest[strings.IndexByte(rest, '/')+1:]
		}
		say(name, p, err)
	}
	_, err = os.Stat(at("loop"))
	say(err)

	// Changes
	say(os.Rename(at("a.txt"), at("sub/moved")), os.Rename(at("a.txt"), at("b")), os.Rename(at("sub/moved"), at("sub/x")))
	say(os.Chmod(at("sub/moved"), 0o400), os.Chmod(at("none"), 0o400))
	when := time.Unix(1234567890, 123456000)
	say(os.Chtimes(at("sub/moved"), time.Time{}, when))
	info, _ = os.Stat(at("sub/moved"))
	say(info.Mode(), info.ModTime().Equal(when))
	say(os.Remove(at("sub")), os.Remove(at("none")), os.Remove(at("link")), os.Remove(at("sub/x/y/2")), os.Remove(at("sub/x/y")))
	say(os.RemoveAll(at("sub")), os.RemoveAll(at("sub")), os.RemoveAll(dir+"/."))

	testPaths(dir, say)
}

func testPaths(dir string, say func(args ...any)) {
	// The environment and the current directory
	say(os.Setenv("OSTEST", "a=b"), os.Getenv("OSTEST"), os.ExpandEnv("$OSTEST ${OSTEST}c"), os.Setenv("", "x"), os.Setenv("a=b", "x"))
	v, ok := os.LookupEnv("OSTEST")
	say(v, ok, len(os.Environ()) > 1)
	os.Unsetenv("OSTEST")
	v, ok = os.LookupEnv("OSTEST")
	say(v, ok, len(os.Args), filepath.IsAbs(os.Args[0]))
	wd, err := os.Getwd()
	say(filepath.IsAbs(wd), err)
	say(os.Chdir(dir), os.Chdir("none"))
	wd, err = os.Getwd()
	real, _ := filepath.EvalSymlinks(dir)
	say(wd == real || wd == dir, err)
	abs, err := filepath.Abs("x/../y")
	say(abs == filepath.Join(wd, "y"), err)
	exe, err := os.Executable()
	say(filepath.IsAbs(exe), err)
	home, err := os.UserHomeDir()
	say(home != "", err)
	cache, err := os.UserCacheDir()
	say(cache != "", err)
	// Paths
	for _, p := range []string{"", ".", "/", "//a//b/", "a/./b/../../c", "../../x", "/../x", "a.b/c.d.ts", "/a/"} {
		d, f := filepath.Split(p)
		say(filepath.Clean(p), filepath.Dir(p), filepath.Base(p), filepath.Ext(p), d, f, filepath.IsAbs(p), filepath.ToSlash(p))
	}
	rel, err := filepath.Rel("/a/b/c", "/a/d")
	say(rel, err)
	_, err = filepath.Rel("a", "/a")
	say(err, filepath.Join("a", "", "../b"), len(filepath.SplitList("/a:/b:")))
	// io/fs over a directory
	say(os.MkdirAll("tree/x", 0o755), os.WriteFile("tree/x/f", []byte("in fs"), 0o644))
	tree := os.DirFS(filepath.Join(dir, "tree"))
	b, err := fs.ReadFile(tree, "x/f")
	say(string(b), err)
	_, err = fs.Stat(tree, "../x")
	say(err)
	_, err = fs.ReadFile(tree, "x/none")
	say(err)
	say(fs.WalkDir(tree, ".", func(path string, d fs.DirEntry, err error) error {
		say(path, d.IsDir(), err)
		return nil
	}))
	// Pipes
	r, w, err := os.Pipe()
	say(err)
	go func() {
		time.Sleep(5 * time.Millisecond)
		w.WriteString("through a pipe")
		w.Close()
	}()
	b, err = io.ReadAll(r)
	say(string(b), err, r.Close())
	// Many goroutines read files.
	done := make(chan int)
	for range 100 {
		go func() {
			sum := 0
			for range 20 {
				b, err := os.ReadFile("tree/x/f")
				if err == nil {
					sum += len(b)
				}
			}
			done <- sum
		}()
	}
	sum := 0
	for range 100 {
		sum += <-done
	}
	say(sum)
	os.Stdout.WriteString("to standard output\n")
	os.Stderr.WriteString("to standard error\n")
	os.Chdir("/")
	os.RemoveAll(filepath.Join(dir, "tree"))
}
