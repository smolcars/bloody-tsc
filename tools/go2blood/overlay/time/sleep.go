package time

import "sync"

//blood:rt.native.sleep
func Sleep(d Duration)

//blood:rt.native.wait_word
func waitWord(p *uint32, seen uint32, ns int64)

//blood:rt.native.wake_word
func wakeWord(p *uint32)

// alarm is what timers and tickers have in common.
type alarm struct {
	when, period int64
	send         chan Time // or
	call         func()
	set          bool // it is in the list
}

// One goroutine serves all alarms. It sleeps until the first of them.
var alarms struct {
	sync.Mutex
	list    []*alarm // sorted by when
	changed uint32   // the first one is another one
	running bool
	stopped int64 // when StopTimers was
}

// start puts the alarm into the list. The caller holds the lock.
func (a *alarm) start(when, period int64) {
	a.when, a.period, a.set = when, period, true
	i := len(alarms.list)
	for i > 0 && alarms.list[i-1].when > when {
		i--
	}
	alarms.list = append(alarms.list, nil)
	copy(alarms.list[i+1:], alarms.list[i:])
	alarms.list[i] = a
	if !alarms.running {
		alarms.running = true
		go serveAlarms()
	} else if i == 0 {
		alarms.changed++
		wakeWord(&alarms.changed)
	}
}

// stop takes the alarm back and says whether it did so in time. As in Go, a time that waits in the
// channel is taken back too.
func (a *alarm) stop() bool {
	was := a.set
	if was {
		for i, x := range alarms.list {
			if x == a {
				alarms.list = append(alarms.list[:i], alarms.list[i+1:]...)
				break
			}
		}
		a.set = false
	}
	if a.send != nil {
		select {
		case <-a.send:
			was = true
		default:
		}
	}
	return was
}

func serveAlarms() {
	alarms.Lock()
	for alarms.running { // forever
		wait := int64(0)
		if len(alarms.list) > 0 {
			a := alarms.list[0]
			now := runtimeNano()
			if a.when <= now {
				alarms.list = alarms.list[1:]
				a.set = false
				if a.period > 0 {
					a.start(a.when+a.period*(1+(now-a.when)/a.period), a.period)
				}
				if a.send != nil {
					select {
					case a.send <- Now():
					default:
					}
				} else {
					f := a.call
					go f()
				}
				continue
			}
			wait = a.when - now
		}
		seen := alarms.changed
		alarms.Unlock()
		waitWord(&alarms.changed, seen, wait)
		alarms.Lock()
	}
}

// ClockChanged is for testing/synctest, which changes to another clock and back: the goroutine above may
// sleep on the old one, until an alarm that comes later than the new ones.
func ClockChanged() {
	alarms.Lock()
	alarms.changed++
	wakeWord(&alarms.changed)
	alarms.Unlock()
}

// StopTimers holds all timers, for a process that stands still from now on: see lsp/picture.go.
func StopTimers() {
	alarms.Lock()
	alarms.stopped = runtimeNano()
}

// StartTimers lets them go on. The time since StopTimers doesn't count. A copy of the process needs a new goroutine for them.
func StartTimers(inCopy bool) {
	now := runtimeNano()
	for _, a := range alarms.list {
		a.when += now - alarms.stopped
	}
	if inCopy && alarms.running {
		go serveAlarms()
	}
	alarms.Unlock()
}

// TimersRun reports whether there is a goroutine for the timers.
func TimersRun() bool {
	alarms.Lock()
	defer alarms.Unlock()
	return alarms.running
}

func when(d Duration) int64 {
	if d <= 0 {
		return runtimeNano()
	}
	t := runtimeNano() + int64(d)
	if t < 0 {
		t = 1<<63 - 1
	}
	return t
}

type Timer struct {
	C     <-chan Time
	alarm *alarm
}

func newAlarm(c chan Time, f func(), d, period Duration) *alarm {
	a := &alarm{send: c, call: f}
	alarms.Lock()
	a.start(when(d), int64(period))
	alarms.Unlock()
	return a
}

func (a *alarm) lockedStop() bool {
	alarms.Lock()
	was := a.stop()
	alarms.Unlock()
	return was
}

func (a *alarm) reset(d, period Duration) bool {
	alarms.Lock()
	was := a.stop()
	a.start(when(d), int64(period))
	alarms.Unlock()
	return was
}

func NewTimer(d Duration) *Timer {
	c := make(chan Time, 1)
	return &Timer{C: c, alarm: newAlarm(c, nil, d, 0)}
}

func (t *Timer) Stop() bool {
	if t.alarm == nil {
		panic("time: Stop called on uninitialized Timer")
	}
	return t.alarm.lockedStop()
}

func (t *Timer) Reset(d Duration) bool {
	if t.alarm == nil {
		panic("time: Reset called on uninitialized Timer")
	}
	return t.alarm.reset(d, 0)
}

func After(d Duration) <-chan Time { return NewTimer(d).C }

func AfterFunc(d Duration, f func()) *Timer { return &Timer{alarm: newAlarm(nil, f, d, 0)} }
