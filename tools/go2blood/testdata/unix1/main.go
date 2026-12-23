// Unix domain sockets, umask, and exec with a signal that stays ignored.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	if os.Getenv("UNIX1") != "" {
		fmt.Println("again:", os.Args[1:], signal.Ignored(syscall.SIGINT), signal.Ignored(syscall.SIGTERM))
		return
	}
	dir, err := os.MkdirTemp("", "unix1-")
	if err != nil {
		panic(err)
	}
	path := filepath.Join(dir, "socket")
	show := func(what string, err error) {
		text := "nil"
		if err != nil {
			text = strings.ReplaceAll(err.Error(), dir, "DIR")
		}
		fmt.Println(what, text, errors.Is(err, net.ErrClosed), errors.Is(err, os.ErrNotExist))
	}

	_, err = net.Dial("unix", path)
	show("nobody listens:", err)
	_, err = net.Listen("unix", filepath.Join(dir, strings.Repeat("long", 40)))
	fmt.Println("too long:", errors.Is(err, syscall.EINVAL))

	l, err := net.Listen("unix", path)
	show("listen:", err)
	_, err = net.Listen("unix", path)
	show("twice:", err)
	served := make(chan string)
	go func() {
		c, err := l.Accept()
		if err != nil {
			panic(err)
		}
		all := make([]byte, 5)
		_, err = io.ReadFull(c, all)
		fmt.Fprintf(c, "you said %s", all)
		c.Close()
		served <- fmt.Sprint(string(all), " ", err)
	}()
	c, err := net.DialTimeout("unix", path, time.Second)
	show("dial:", err)
	c.Write([]byte("hello"))
	all, err := io.ReadAll(c)
	fmt.Println(string(all), err, "|", <-served)
	c.Close()
	_, err = c.Read(make([]byte, 1))
	fmt.Println(errors.Is(err, net.ErrClosed), c.RemoteAddr().Network(), strings.ReplaceAll(c.RemoteAddr().String(), dir, "DIR"))

	// Closing it ends a call of Accept that waits.
	ended := make(chan error)
	go func() {
		_, err := l.Accept()
		ended <- err
	}()
	time.Sleep(20 * time.Millisecond)
	show("close:", l.Close())
	show("accept:", <-ended)
	show("close:", l.Close())
	_, err = os.Stat(path)
	fmt.Println("removed:", errors.Is(err, os.ErrNotExist))

	old := syscall.Umask(0o077)
	os.WriteFile(path, nil, 0o666)
	info, _ := os.Stat(path)
	fmt.Println(info.Mode(), syscall.Umask(old) == 0o077)
	os.RemoveAll(dir)

	signal.Ignore(syscall.SIGINT)
	os.Setenv("UNIX1", "1")
	fmt.Println(syscall.Exec(dir, nil, nil))
	fmt.Println(syscall.Exec("/proc/self/exe", []string{"x", "a", "b"}, os.Environ()))
}
