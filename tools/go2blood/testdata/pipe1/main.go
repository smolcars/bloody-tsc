// Pipes that are full or empty while only one goroutine may run at a time.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
)

func main() {
	runtime.GOMAXPROCS(1)

	// More than a pipe holds: the reader has to run while the writer waits.
	r, w, _ := os.Pipe()
	done := make(chan []byte)
	read := func() {
		b, _ := io.ReadAll(r)
		done <- b
	}
	go read()
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<14)
	n, err := w.Write(data)
	fmt.Println(n, err, w.Close(), bytes.Equal(<-done, data), r.Close())

	// Several writers: the bytes of one write stay together.
	r, w, _ = os.Pipe()
	go read()
	var writers sync.WaitGroup
	for i := range 4 {
		writers.Go(func() {
			for range 3 {
				w.Write(bytes.Repeat([]byte{byte('a' + i)}, 100000))
			}
		})
	}
	writers.Wait()
	w.Close()
	all := <-done
	whole := true
	for i := 0; i < len(all); i += 100000 {
		whole = whole && bytes.Count(all[i:i+100000], all[i:i+1]) == 100000
	}
	fmt.Println(len(all), whole)

	// Close ends a write that waits.
	r, w, _ = os.Pipe()
	go func() {
		time.Sleep(20 * time.Millisecond)
		w.Close()
	}()
	n, err = w.Write(make([]byte, 1<<20))
	fmt.Println(n < 1<<20, err, errors.Is(err, os.ErrClosed))
	r.Close()

	// Nobody reads anymore.
	r, w, _ = os.Pipe()
	r.Close()
	n, err = w.Write([]byte("x"))
	fmt.Println(n, err, errors.Is(err, syscall.EPIPE))
	n, err = w.Write(nil)
	fmt.Println(n, err)

	// The plain system call waits as long as it takes.
	r, w, _ = os.Pipe()
	go func() {
		time.Sleep(250 * time.Millisecond)
		syscall.Write(int(w.Fd()), []byte("late"))
		w.Close()
	}()
	b := make([]byte, 8)
	n, err = syscall.Read(int(r.Fd()), b)
	fmt.Println(n, err, string(b[:n]))
	n, err = syscall.Read(int(r.Fd()), b)
	fmt.Println(n, err)

	// A pipe with a name, whose reader stops in the middle of a write.
	runtime.GOMAXPROCS(4)
	dir, _ := os.MkdirTemp("", "")
	defer os.RemoveAll(dir)
	name := dir + "/fifo"
	fmt.Println(exec.Command("mkfifo", name).Run())
	go func() {
		r, _ := os.Open(name)
		io.ReadFull(r, make([]byte, 4096))
		r.Close()
	}()
	w, _ = os.OpenFile(name, os.O_WRONLY, 0)
	n, err = w.Write(make([]byte, 1<<18))
	fmt.Println(n >= 4096, n < 1<<18, errors.Is(err, syscall.EPIPE))
}
