// Package signal is Go's, on top of rt/process.blood. The runtime's first thread waits for signals, and
// a goroutine passes them on.
package signal

import (
	"os"
	"syscall"
)

const numSig = 65

// how: 0 is what the system does by itself, 1 nothing, 2 that signalWait returns it.
//
//blood:rt.native.signal_action
func signalAction(sig, how int)

//blood:rt.native.signal_ignored
func signalIgnored(sig int) bool

// signalWait returns a bit for each signal that arrived.
//
//blood:rt.native.signal_wait
func signalWait() uint64

func init() { watchSignalLoop = passOn }

func passOn() {
	for watchSignalLoop != nil { // forever
		got := signalWait()
		for sig := range 64 {
			if got>>sig&1 != 0 {
				process(syscall.Signal(sig))
			}
		}
	}
}

func signum(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok && 0 <= s && s < numSig {
		return int(s)
	}
	return -1
}

func enableSignal(sig int)  { signalAction(sig, 2) }
func disableSignal(sig int) { signalAction(sig, 0) }
func ignoreSignal(sig int)  { signalAction(sig, 1) }
