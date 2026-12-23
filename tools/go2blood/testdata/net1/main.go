// A pipe of package net with its deadlines, and the fields of a struct as an iterator.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"reflect"
	"time"
)

type union struct {
	A *int
	B *string
	c []int
}

func main() {
	a, b := net.Pipe()
	done := make(chan string)
	go func() {
		all, err := io.ReadAll(b)
		done <- fmt.Sprintf("%q %v", all, err)
	}()
	for _, s := range []string{"one ", "", "two ", "three"} {
		n, err := a.Write([]byte(s))
		fmt.Println(n, err)
	}
	fmt.Println(a.LocalAddr(), a.RemoteAddr().Network())
	fmt.Println(a.Close(), <-done)
	_, err := a.Write([]byte("x"))
	fmt.Println(err, err == io.ErrClosedPipe)

	// A deadline ends a read, and a later one allows it again.
	a, b = net.Pipe()
	a.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	_, err = a.Read(make([]byte, 4))
	fmt.Println(err, errors.Is(err, os.ErrDeadlineExceeded))
	a.SetReadDeadline(time.Time{})
	go b.Write([]byte("late"))
	buf := make([]byte, 4)
	n, err := io.ReadFull(a, buf)
	fmt.Println(n, err, string(buf))
	b.Close()
	_, err = a.Read(buf)
	fmt.Println(err)

	s := "text"
	for f, v := range reflect.ValueOf(&union{B: &s}).Elem().Fields() {
		fmt.Println(f.Name, f.Type, f.Index, v.IsNil(), v.CanSet())
		if f.Name == "B" {
			break
		}
	}
}
