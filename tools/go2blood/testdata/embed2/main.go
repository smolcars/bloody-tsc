// The text of a file that is part of a program can't change.
package main

import _ "embed"

//go:embed a.txt
var text string // PROBLEM assigning or pointing to a variable with a file

func main() {
	p := &text
	text = "x"
	println(text, *p)
}
