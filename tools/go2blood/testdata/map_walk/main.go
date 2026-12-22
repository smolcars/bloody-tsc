package main

import (
	"os"
	"strconv"
)

//blood:rt.native.write_out
func write(b []byte) { os.Stdout.Write(b) }

func out(s string) { write([]byte(s + "\n")) }

func main() {
	// Stress map walk with deletes and rebuilds across >64 entries
	m := make(map[int]int)
	for i := 0; i < 200; i++ {
		m[i] = i * 10
	}
	visited := 0
	sum := 0
	for k, v := range m {
		visited++
		sum += v
		// Delete future even keys, trigger rebuilds by inserting new keys
		if k%2 == 1 && k+1 < 200 {
			delete(m, k+1)
		}
		if k == 10 || k == 80 || k == 150 {
			for j := 0; j < 20; j++ {
				delete(m, k+j+1)
			}
			for j := 1000 + k*10; j < 1000+k*10+30; j++ {
				m[j] = 1
			}
		}
	}
	// Check every remaining key in m is valid and consistent
	count := 0
	for range m {
		count++
	}
	out("len_match=" + strconv.FormatBool(count == len(m)) + " visited_pos=" + strconv.FormatBool(visited > 50 && sum > 0))
}
