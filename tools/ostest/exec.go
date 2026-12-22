package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func testExec() {
	say := func(args ...any) { show("no such text", args...) }
	out, err := exec.Command("sh", "-c", "echo out; echo err >&2").Output()
	say(string(out), err)
	out, err = exec.Command("sh", "-c", "echo out; echo err >&2; exit 3").CombinedOutput()
	say(string(out), err)
	exit, ok := errors.AsType[*exec.ExitError](err)
	say(ok, exit.ExitCode(), exit.ProcessState.String(), exit.Success())
	_, err = exec.Command("no-such-program-x").Output()
	say(err, errors.Is(err, exec.ErrNotFound))
	_, err = exec.Command("/no/such/program").Output()
	say(err)
	_, err = exec.LookPath("/etc")
	say(err)
	p, err := exec.LookPath("sh")
	say(filepath.Base(p), filepath.IsAbs(p), err)

	// Input, environment, directory
	cmd := exec.Command("sh", "-c", `cat; echo "$X"; pwd`)
	cmd.Stdin = strings.NewReader(strings.Repeat("0123456789", 30000))
	cmd.Env = append(os.Environ(), "X=1", "X=two words")
	cmd.Dir = "/usr"
	var b bytes.Buffer
	cmd.Stdout = &b
	say(cmd.Run(), b.Len(), b.String()[300000:])
	cmd = exec.Command("true")
	cmd.Dir = "/none"
	say(cmd.Run())

	// A conversation, then the end by a signal
	cmd = exec.Command("cat")
	in, _ := cmd.StdinPipe()
	reply, _ := cmd.StdoutPipe()
	say(cmd.Start())
	buf := make([]byte, 100)
	for _, s := range []string{"one", "two"} {
		io.WriteString(in, s)
		n, err := reply.Read(buf)
		say(string(buf[:n]), err)
	}
	say(cmd.Process.Signal(syscall.Signal(0)), cmd.Process.Kill())
	say(cmd.Wait(), cmd.ProcessState.String(), cmd.ProcessState.ExitCode(), cmd.Process.Kill())
	p2, err := os.FindProcess(os.Getpid())
	say(p2.Signal(syscall.Signal(0)), err)

	// Time limits. The second program leaves a child that keeps the pipe open.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	begin := time.Now()
	say(exec.CommandContext(ctx, "sleep", "5").Run(), time.Since(begin) < 2*time.Second, ctx.Err())
	cmd = exec.Command("sh", "-c", "sleep 3 & echo started")
	cmd.Stdout = &b
	cmd.WaitDelay = 50 * time.Millisecond
	say(cmd.Run(), time.Since(begin) < 2*time.Second)

	testSignals(say)
}

func testSignals(say func(args ...any)) {
	c := make(chan os.Signal, 4)
	signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
	syscall.Kill(os.Getpid(), syscall.SIGTERM)
	say((<-c).String())
	syscall.Kill(os.Getpid(), syscall.SIGINT)
	say((<-c).String())
	signal.Stop(c)
	signal.Ignore(syscall.SIGINT)
	say(signal.Ignored(syscall.SIGINT), signal.Ignored(syscall.SIGTERM))
	syscall.Kill(os.Getpid(), syscall.SIGINT)
	time.Sleep(10 * time.Millisecond)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP)
	syscall.Kill(os.Getpid(), syscall.SIGHUP)
	<-ctx.Done()
	say(ctx.Err(), len(c))
	stop()
}
