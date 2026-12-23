// Command initorder initializes packages. Go takes the first one by name whose imports are done, also if
// only a constant or a type of it is used.
package main

import (
	"github.com/microsoft/TypeScript/tsc/cmd/initorder/a"
	"github.com/microsoft/TypeScript/tsc/cmd/initorder/b"
	"github.com/microsoft/TypeScript/tsc/cmd/initorder/d"
	_ "github.com/microsoft/TypeScript/tsc/cmd/initorder/z"
)

func init() { println("main") }

func main() { println(a.N, b.N, d.N) }
