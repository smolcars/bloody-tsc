package testing

import "time"

// B is a benchmark. No program that go2blood writes runs one: it is here so that the files with
// benchmarks compile, and for tests that call Benchmark.
type B struct {
	common
	N     int
	loops int
	start time.Time
	spent time.Duration
}

type BenchmarkResult struct {
	N int
	T time.Duration
}

func (r BenchmarkResult) NsPerOp() int64 { return r.T.Nanoseconds() / int64(max(r.N, 1)) }

// Benchmark runs f with N = 1.
func Benchmark(f func(b *B)) BenchmarkResult {
	b := &B{common: common{name: "Benchmark"}, N: 1}
	b.ResetTimer()
	b.call(func() { f(b) })
	b.StopTimer()
	b.finish()
	return BenchmarkResult{N: b.N, T: b.spent}
}

func (b *B) Run(name string, f func(b *B)) bool {
	sub := &B{common: common{name: b.subName(name), parent: &b.common}, N: b.N}
	sub.ResetTimer()
	sub.run(func() { f(sub) })
	return !sub.failed
}

func (b *B) Loop() bool {
	b.loops++
	return b.loops <= b.N
}

func (b *B) StartTimer() {
	if b.start.IsZero() {
		b.start = time.Now()
	}
}

func (b *B) StopTimer() {
	b.spent = b.Elapsed()
	b.start = time.Time{}
}

func (b *B) ResetTimer() {
	b.spent = 0
	b.start = time.Now()
}

func (b *B) Elapsed() time.Duration {
	if b.start.IsZero() {
		return b.spent
	}
	return b.spent + time.Since(b.start)
}

func (b *B) ReportAllocs() {}

func (b *B) ReportMetric(n float64, unit string) {}

func (b *B) SetBytes(n int64) {}

func (b *B) SetParallelism(p int) {}

type PB struct{ left int }

func (pb *PB) Next() bool {
	pb.left--
	return pb.left >= 0
}

func (b *B) RunParallel(body func(*PB)) { body(&PB{left: b.N}) }
