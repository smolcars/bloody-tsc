// Package testing replaces Go's. A program made with go2blood -tests runs the tests it is asked for,
// one after the other, and prints what go test -v prints, without the times and the line numbers:
//
//	unittest                 runs all tests
//	unittest TestA TestB     runs these
//	unittest list            prints their names
//	unittest -test.run=^TestA$ -- word    runs TestA, for which the words are
//
// Parallel does nothing. Each test has its own goroutine. FailNow and SkipNow end it by never
// returning, so its deferred calls do not run; the functions given to Cleanup do. A panic ends the
// program, as in Go: tools/gotest.sh then runs the tests that are left, each in a process of its own.
package testing

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// An Entry is a line of the table that the translator writes.
type Entry struct {
	Package string // as internal/core
	Name    string
	Test    func(*T)
	Fuzz    func(*F)
}

// M runs the tests. A package can have a TestMain that does something before and after.
type M struct {
	Package string
	tests   []Entry
	code    int
}

// Start takes the tests of the package that the variable TEST_PACKAGE names. It is only needed if the
// program has the tests of more than one.
func Start(all []Entry) *M {
	m := &M{Package: os.Getenv("TEST_PACKAGE")}
	if m.Package == "" && len(all) > 0 && all[0].Package == all[len(all)-1].Package {
		m.Package = all[0].Package
	}
	for _, e := range all {
		if m.Package == "" || m.Package == e.Package {
			m.tests = append(m.tests, e)
		}
	}
	return m
}

func (m *M) Run() (code int) {
	if !flag.Parsed() {
		flag.Parse()
	}
	names := flag.Args()
	if len(names) == 1 && names[0] == "list" {
		for _, e := range m.tests {
			show(e.Name + "\n")
		}
		return 0
	}
	pattern := flag.Lookup("test.run").Value.String()
	if pattern != "" {
		names = nil // The words after the flags are for the test itself.
		quiet = flag.Lookup("test.v").Value.String() != "true"
	}
	root := &common{}
	for _, e := range m.tests {
		if len(names) > 0 && !contains(names, e.Name) || !matches(pattern, e.Name) {
			continue
		}
		t := &T{common: common{name: e.Name, parent: root}}
		t.run(func() {
			if e.Fuzz != nil {
				e.Fuzz(&F{common: &t.common, t: t})
			} else {
				e.Test(t)
			}
		})
	}
	if root.failed {
		m.code = 1
		show("FAIL\n")
	} else {
		show("PASS\n")
	}
	return m.code
}

func (m *M) Exit() { os.Exit(m.code) }

// quiet: only tests that fail say so, as in Go without -v.
var quiet bool

// matches is for tests that start themselves as another program: they give a name as ^TestX$. No other
// regular expressions work.
func matches(pattern, name string) bool {
	word, start := strings.CutPrefix(pattern, "^")
	word, end := strings.CutSuffix(word, "$")
	i := strings.Index(name, word)
	return i >= 0 && (!start || i == 0) && (!end || strings.HasSuffix(name, word) && (!start || name == word))
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func show(s string) { write([]byte(s)) }

// TB is what tests and benchmarks have in common.
type TB interface {
	ArtifactDir() string
	Attr(key, value string)
	Cleanup(func())
	Error(args ...any)
	Errorf(format string, args ...any)
	Fail()
	FailNow()
	Failed() bool
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	Helper()
	Log(args ...any)
	Logf(format string, args ...any)
	Name() string
	Setenv(key, value string)
	Chdir(dir string)
	Skip(args ...any)
	SkipNow()
	Skipf(format string, args ...any)
	Skipped() bool
	TempDir() string
	Context() context.Context
	Output() io.Writer
	private()
}

type common struct {
	name     string
	parent   *common
	mu       sync.Mutex // for the fields up to subs
	failed   bool
	skipped  bool
	cleanups []func()
	subs     map[string]int // how often each name of a subtest was used
	end      chan bool      // gets a value when the function returned or gave up
	ctx      context.Context
	cancel   context.CancelFunc
	tempDir  string
	temps    int
}

// T is a running test.
type T struct{ common }

func (c *common) private() {}

func (c *common) Name() string { return c.name }

func (c *common) Helper() {}

func (t *T) Parallel() {}

func (t *T) Deadline() (deadline time.Time, ok bool) { return time.Time{}, false }

// call runs f in a goroutine and waits until it returns or gives up.
func (c *common) call(f func()) {
	c.end = make(chan bool, 1)
	go func() {
		f()
		c.end <- true
	}()
	<-c.end
}

// giveUp ends the function that call runs.
func (c *common) giveUp() {
	c.end <- false
	select {}
}

// run runs the function of a test, then the cleanups, and prints the result.
func (c *common) run(f func()) {
	if !quiet {
		show("=== RUN   " + c.name + "\n")
	}
	c.call(f)
	c.finish()
	result := "PASS"
	if c.failed {
		result = "FAIL"
	} else if c.skipped {
		result = "SKIP"
	}
	if !quiet || c.failed {
		show("--- " + result + ": " + c.name + "\n")
	}
}

func (c *common) finish() {
	if c.cancel != nil {
		c.cancel()
	}
	for {
		c.mu.Lock()
		n := len(c.cleanups)
		if n == 0 {
			c.mu.Unlock()
			return
		}
		f := c.cleanups[n-1]
		c.cleanups = c.cleanups[:n-1]
		c.mu.Unlock()
		c.call(f)
	}
}

// TEST_SHARD=2/8 in the environment runs the third of every eight subtests of the tests, so that many
// processes can share one big test.
var shard, shards, turn = func() (int, int, int) {
	i, n, ok := strings.Cut(os.Getenv("TEST_SHARD"), "/")
	if !ok {
		return 0, 1, 0
	}
	a, _ := strconv.Atoi(i)
	b, _ := strconv.Atoi(n)
	return a, b, 0
}()

func takes() bool {
	turn++
	return (turn-1)%shards == shard
}

// Run runs a subtest.
func (t *T) Run(name string, f func(t *T)) bool {
	if t.parent != nil && t.parent.parent == nil && !takes() {
		return true
	}
	sub := &T{common: common{name: t.subName(name), parent: &t.common}}
	sub.run(func() { f(sub) })
	return !sub.failed
}

// Bubble is for testing/synctest: run runs f with a T of its own, which has the name of t, and end
// passes on how it went.
func (t *T) Bubble(f func(t *T)) (run, end func()) {
	in := &T{common: common{name: t.name, parent: &t.common}}
	run = func() {
		in.call(func() { f(in) })
		in.finish()
	}
	end = func() {
		if in.failed {
			t.FailNow()
		} else if in.skipped {
			t.SkipNow()
		}
	}
	return run, end
}

func (c *common) Fail() {
	for ; c != nil; c = c.parent {
		c.mu.Lock()
		c.failed = true
		c.mu.Unlock()
	}
}

func (c *common) Failed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failed
}

func (c *common) FailNow() {
	c.Fail()
	c.giveUp()
}

func (c *common) SkipNow() {
	c.mu.Lock()
	c.skipped = true
	c.mu.Unlock()
	c.giveUp()
}

func (c *common) Skipped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.skipped
}

func (c *common) log(text string) {
	text = strings.TrimSuffix(text, "\n")
	show("    " + strings.ReplaceAll(text, "\n", "\n        ") + "\n")
}

func (c *common) Log(args ...any) { c.log(fmt.Sprintln(args...)) }

func (c *common) Logf(format string, args ...any) { c.log(fmt.Sprintf(format, args...)) }

func (c *common) Error(args ...any) {
	c.log(fmt.Sprintln(args...))
	c.Fail()
}

func (c *common) Errorf(format string, args ...any) {
	c.log(fmt.Sprintf(format, args...))
	c.Fail()
}

func (c *common) Fatal(args ...any) {
	c.log(fmt.Sprintln(args...))
	c.FailNow()
}

func (c *common) Fatalf(format string, args ...any) {
	c.log(fmt.Sprintf(format, args...))
	c.FailNow()
}

func (c *common) Skip(args ...any) {
	c.log(fmt.Sprintln(args...))
	c.SkipNow()
}

func (c *common) Skipf(format string, args ...any) {
	c.log(fmt.Sprintf(format, args...))
	c.SkipNow()
}

type output struct{}

func (output) Write(b []byte) (n int, err error) {
	write(b)
	return len(b), nil
}

func (c *common) Output() io.Writer { return output{} }

func (c *common) Attr(key, value string) {
	show("=== ATTR  " + c.name + " " + key + " " + value + "\n")
}

// Cleanup adds a function to call when the test and its subtests are done. The last one runs first.
func (c *common) Cleanup(f func()) {
	c.mu.Lock()
	c.cleanups = append(c.cleanups, f)
	c.mu.Unlock()
}

func (c *common) Context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
	}
	return c.ctx
}

func (c *common) TempDir() string {
	if c.tempDir == "" {
		dir, err := os.MkdirTemp("", "unittest")
		if err != nil {
			c.Fatalf("TempDir: %v", err)
		}
		c.tempDir = dir
		c.Cleanup(func() {
			if err := os.RemoveAll(dir); err != nil {
				c.Errorf("TempDir RemoveAll cleanup: %v", err)
			}
		})
	}
	c.temps++
	dir := filepath.Join(c.tempDir, fmt.Sprintf("%03d", c.temps))
	if err := os.Mkdir(dir, 0o777); err != nil {
		c.Fatalf("TempDir: %v", err)
	}
	return dir
}

func (c *common) ArtifactDir() string { return c.TempDir() }

func (c *common) Setenv(key, value string) {
	old, ok := os.LookupEnv(key)
	if err := os.Setenv(key, value); err != nil {
		c.Fatalf("cannot set environment variable: %v", err)
	}
	c.Cleanup(func() {
		if ok {
			os.Setenv(key, old)
		} else {
			os.Unsetenv(key)
		}
	})
}

func (c *common) Chdir(dir string) {
	old, err := os.Getwd()
	if err == nil {
		err = os.Chdir(dir)
	}
	if err != nil {
		c.Fatal(err)
	}
	c.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			panic("testing.Chdir: " + err.Error())
		}
	})
}

// subName gives a subtest the name that it has in Go: without spaces, and with a number if the name
// was used before.
func (c *common) subName(name string) string {
	empty := name == ""
	name = c.name + "/" + rewrite(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subs == nil {
		c.subs = map[string]int{}
	}
	n := c.subs[name]
	c.subs[name] = n + 1
	if n == 0 && !empty {
		return name
	}
	numbered := fmt.Sprintf("%s#%02d", name, n)
	c.subs[numbered]++
	return numbered
}

func rewrite(s string) string {
	b := []byte{}
	for _, r := range s {
		switch {
		case isSpace(r):
			b = append(b, '_')
		case !strconv.IsPrint(r):
			q := strconv.QuoteRune(r)
			b = append(b, q[1:len(q)-1]...)
		default:
			b = append(b, string(r)...)
		}
	}
	return string(b)
}

func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// Init makes the flags that tests look at. Nothing here uses their values: the names of the tests are
// arguments.
func Init() {
	flag.String("test.run", "", "")
	flag.String("test.fuzz", "", "")
	flag.Bool("test.v", false, "")
	flag.Bool("test.short", false, "")
}

func init() { Init() }

func Short() bool { return false }

func Verbose() bool { return !quiet }

func Testing() bool { return true }

func CoverMode() string { return "" }

// AllocsPerRun would count allocations. Nothing is ever freed here, and nobody counts, so it is 0.
func AllocsPerRun(runs int, f func()) (avg float64) {
	for range runs + 1 {
		f()
	}
	return 0
}
