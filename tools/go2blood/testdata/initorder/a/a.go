package a

import "github.com/microsoft/TypeScript/tsc/cmd/initorder/c"

var N = c.N + 1

func init() { println("a") }
