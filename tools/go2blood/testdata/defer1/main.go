// Command defer1 checks the order of deferred calls, wherever the defer statements are.
package main

import (
	"fmt"
	"sync"
)

func say(s string) { fmt.Println(s) }

func mixed(a, b bool) {
	defer say("first")
	if a {
		defer say("in a")
		if b {
			defer say("in b")
		}
	}
	defer say("last")
	switch {
	case b:
		x := "case"
		defer func() { say(x) }()
		x = "changed"
	}
	say("body")
}

func early(n int) (r int) {
	if n > 0 {
		defer func() { r *= 10 }()
	}
	defer func() { r++ }()
	if n > 1 {
		return n
	}
	defer say("not early")
	return 5
}

func main() {
	for i := range 4 {
		fmt.Println("mixed", i)
		mixed(i&1 != 0, i&2 != 0)
	}
	fmt.Println(early(0), early(1), early(2))
	// sync.Once unlocks after it has noted that it is done.
	for range 20000 {
		calls := 0
		var once sync.Once
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() { once.Do(func() { calls++ }) })
		}
		wg.Wait()
		if calls != 1 {
			fmt.Println("once ran", calls)
		}
	}
}
