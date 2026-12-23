// Command panic1 looks at the values of panics, and ends with one whose message comes from a method.
package main

import (
	"errors"
	"fmt"
	"os"
)

type Code int

type Fault struct{ at string }

func (f *Fault) Error() string { return "fault at " + f.at }

func recovered(f func()) {
	defer func() {
		r := recover()
		err, ok := r.(error)
		fmt.Println(r, ok, err)
	}()
	f()
}

func main() {
	recovered(func() { panic(Code(3)) })
	recovered(func() { panic(errors.New("an error")) })
	recovered(func() { panic(&Fault{"home"}) })
	recovered(func() { fmt.Println([]int{1}[len(os.Args)]) })
	recovered(func() { fmt.Println([4]byte(make([]byte, 3))) })
	short := []byte("abc")
	fmt.Println([2]byte(short))
	ints := [2]int([]int{4, 5, 6})
	ints[0]++
	fmt.Println(ints)
	panic(&Fault{"the end"})
}
