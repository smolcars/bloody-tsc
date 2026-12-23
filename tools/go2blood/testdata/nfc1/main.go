// Unicode normalization, which only macOS needs: a file is found there by both forms of its name.
package main

import (
	"fmt"

	"golang.org/x/text/unicode/norm"
)

func main() {
	for _, s := range []string{
		"", "/private/var/folders/ab/T/tsc-watch-x1", "caf\u00e9", "cafe\u0301", "/a/cafe\u0301/b.ts",
		"\u1100\u1161\u11a8", "\uac01", "a\u0323\u0307", "a\u0307\u0323", "\u212b", "\u0344x", "\xff\xfebad", "\u00df\u03a9\u2126",
	} {
		c := norm.NFC.String(s)
		fmt.Printf("%q %q %v %v %q\n", s, c, norm.NFC.IsNormalString(s), c == s, norm.NFD.String(s))
	}
}
