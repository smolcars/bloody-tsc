// The go statement and defer with all kinds of functions.
package main

import (
	"fmt"
	"os"
	"strings"
)

type job struct {
	run  func(int)
	name string
}

func (j job) start(done chan bool)     { fmt.Println("start", j.name); done <- true }
func (j *job) startPtr(done chan bool) { fmt.Println("startPtr", j.name); done <- true }

type starter interface{ start(done chan bool) }

var global = func(n int) { fmt.Println("global", n) }

func spin(n *int) {
	for {
		*n++
		if *n == 100 {
			fmt.Println("spun")
			os.Exit(3)
		}
	}
}

func forever() {
	select {}
}

func generic[T any](x T, done chan bool) { fmt.Println("generic", x); done <- true }

func main() {
	done := make(chan bool)
	j := job{func(n int) { fmt.Println("field", n); done <- true }, "one"}
	go j.run(1)
	j.run = nil
	<-done
	go j.start(done)
	<-done
	go j.startPtr(done)
	<-done
	go starter(j).start(done)
	<-done
	go generic("x", done)
	<-done
	go generic[any](5, done)
	<-done
	go job.start(j, done)
	<-done
	go func(f func(string) string, s string) { fmt.Println(f(s)); done <- true }(strings.ToUpper, "up")
	<-done
	func() {
		defer global(2)
		global = func(n int) { fmt.Println("changed", n) }
		defer global(3)
		k := job{func(n int) { fmt.Println("deferred", n) }, "k"}
		defer k.run(4)
		k.run = nil
	}()
	go forever()
	n := 0
	spin(&n)
}
