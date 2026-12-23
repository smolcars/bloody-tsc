// Package synctest runs a test with a clock of its own: see rt/bubble.blood.
package synctest

import (
	"sync/atomic"
	"testing"
	"time"
)

//blood:rt.native.bubble_run
func bubble(f func(), done *uint32)

//blood:rt.native.bubble_wait
func Wait()

func Test(t *testing.T, f func(*testing.T)) {
	run, end := t.Bubble(f)
	done := new(uint32)
	bubble(func() {
		time.ClockChanged()
		run()
		atomic.StoreUint32(done, 1)
	}, done)
	time.ClockChanged()
	end()
}

func Sleep(d time.Duration) {
	time.Sleep(d)
	Wait()
}
