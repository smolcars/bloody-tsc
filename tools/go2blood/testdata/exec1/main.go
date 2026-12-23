// Programs with more files than the three standard streams.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

func main() {
	var files []*os.File
	var ends []*os.File
	for range 4 {
		r, w, err := os.Pipe()
		if err != nil {
			panic(err)
		}
		ends = append(ends, r)
		files = append(files, w)
	}
	// In reverse, so that numbers of the new program are taken by other files here.
	files[0], files[1], files[2], files[3] = files[3], files[2], files[1], files[0]
	cmd := exec.Command("/bin/sh", "-c", "read x; echo $x; echo three >&3; echo four >&4; echo five >&5; echo six >&6; echo seven >&7; exit 4")
	cmd.Stdin = strings.NewReader("zero\n")
	cmd.ExtraFiles = append(files, os.Stderr)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	fmt.Printf("%q %v\n", out, err)
	for _, f := range files {
		f.Close()
	}
	for _, f := range ends {
		b, err := io.ReadAll(f)
		fmt.Printf("%q %v\n", b, err)
	}

	cmd = exec.Command("/bin/true")
	cmd.ExtraFiles = []*os.File{os.Stdin}
	fmt.Println(cmd.Run())

	// Standard output and error swapped, as numbers 0 to 2 all in use.
	cmd = exec.Command("/bin/sh", "-c", "echo out; echo err >&2")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stdout
	fmt.Println(cmd.Run())

	// C ends a string at a zero byte, so there can't be one.
	fmt.Println(exec.Command("/bin/true", "a\x00b").Run())
	cmd = exec.Command("/bin/true")
	cmd.Env = []string{"A=b\x00c"}
	fmt.Println(cmd.Run())
	_, err = os.StartProcess("/bin/true", []string{"true"}, &os.ProcAttr{Env: []string{"A=b\x00c"}})
	fmt.Println(err)
}
