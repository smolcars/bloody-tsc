package main

import (
	"sync/atomic"
	"time"
)

func testTime() {
	// The clock
	start := time.Now()
	time.Sleep(3 * time.Millisecond)
	d := time.Since(start)
	println("sleep", d >= 3*time.Millisecond && d < time.Second, start.Before(time.Now()), time.Now().Year() >= 2026)
	println("monotonic", start.Round(0).Equal(start), time.Until(start) < 0)
	// Dates
	t := time.Date(2024, time.February, 29, 23, 59, 58, 123456789, time.UTC)
	println(t.Format(time.RFC3339Nano), t.Format("Mon Jan _2 15:04:05 2006"), t.Weekday().String(), t.YearDay())
	println(t.AddDate(1, 0, 1).String(), t.Truncate(time.Hour).Unix(), t.UnixMilli())
	p, err := time.Parse(time.RFC3339, "2020-07-01T12:30:00+02:00")
	println(p.UTC().String(), err == nil)
	_, err = time.Parse("2006-01-02", "2020-13-01")
	println(err.Error())
	println((90*time.Minute + 1500*time.Millisecond).String(), time.Duration(1234567).String())
	// The local zone, in winter and summer
	for _, m := range []time.Month{time.January, time.July} {
		l := time.Date(2025, m, 1, 12, 0, 0, 0, time.Local)
		name, offset := l.Zone()
		println(name, offset, l.UTC().String(), l.String())
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		println(err.Error())
	} else {
		println(time.Unix(1751371200, 0).In(ny).String())
	}
	testTimers()
}

func testTimers() {
	// In order of their times, not of their start.
	order := make(chan int, 10)
	for _, i := range []int{5, 1, 4, 2, 3} {
		time.AfterFunc(time.Duration(i)*20*time.Millisecond, func() { order <- i })
	}
	for range 5 {
		print(<-order, " ")
	}
	println()
	select {
	case <-time.After(5 * time.Millisecond):
		println("after")
	case <-order:
		println("wrong")
	}
	// Stop and reset
	var ran atomic.Bool
	f := time.AfterFunc(30*time.Millisecond, func() { ran.Store(true) })
	println("stop", f.Stop(), f.Stop())
	time.Sleep(40 * time.Millisecond)
	println("ran", ran.Load(), f.Reset(time.Millisecond))
	time.Sleep(20 * time.Millisecond)
	println("ran", ran.Load(), f.Stop())
	t := time.NewTimer(time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	println("reset", t.Reset(10*time.Millisecond), len(t.C))
	begin := time.Now()
	<-t.C
	println(time.Since(begin) > 5*time.Millisecond, t.Stop())
	// Tickers
	tick := time.NewTicker(10 * time.Millisecond)
	begin = time.Now()
	for range 5 {
		<-tick.C
	}
	took := time.Since(begin)
	println("ticks", took >= 45*time.Millisecond && took < 200*time.Millisecond)
	tick.Reset(time.Hour)
	select {
	case <-tick.C:
		println("tick")
	case <-time.After(20 * time.Millisecond):
		println("no tick")
	}
	tick.Stop()
	// Many timers
	var n atomic.Int32
	for i := range 2000 {
		time.AfterFunc(time.Duration(i%7)*time.Millisecond, func() { n.Add(1) })
	}
	for n.Load() < 2000 {
		time.Sleep(time.Millisecond)
	}
	println("many", n.Load())
}
