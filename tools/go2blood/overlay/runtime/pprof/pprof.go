// Package pprof replaces Go's. Nothing watches the program while it runs, so a profile does not say where
// the time or the memory went. It has one entry, with what the whole program used. For more there are
// tools of the system, such as perf.
package pprof

import (
	"errors"
	"io"
	"time"
)

const wholeProgram = "the whole program (this build can't tell its parts apart)"

//blood:rt.native.processor_time
func processorTime() int64

//blood:rt.native.memory_used
func memoryUsed() uint64

// The profile of the processor that is being made, if any.
var cpu struct {
	to    io.Writer
	start time.Time
	used  int64
}

func StartCPUProfile(w io.Writer) error {
	if cpu.to != nil {
		return errors.New("cpu profiling already in use")
	}
	cpu.to, cpu.start, cpu.used = w, time.Now(), processorTime()
	return nil
}

func StopCPUProfile() {
	if cpu.to == nil {
		return
	}
	_ = write(cpu.to, cpu.start, time.Since(cpu.start), "cpu", "nanoseconds", processorTime()-cpu.used)
	cpu.to = nil
}

func WriteHeapProfile(w io.Writer) error { return Lookup("heap").WriteTo(w, 0) }

// Profile is one of the kinds that Go has from the start.
type Profile struct{ name string }

func NewProfile(name string) *Profile { return &Profile{name: name} }

func Lookup(name string) *Profile { return &Profile{name: name} }

func Profiles() []*Profile { return []*Profile{Lookup("allocs"), Lookup("heap")} }

func (p *Profile) Name() string { return p.name }

func (p *Profile) Count() int { return 0 }

func (p *Profile) Add(value any, skip int) {}

func (p *Profile) Remove(value any) {}

func (p *Profile) WriteTo(w io.Writer, debug int) error {
	switch p.name {
	case "allocs":
		return write(w, time.Now(), 0, "alloc_space", "bytes", int64(memoryUsed()))
	case "heap":
		return write(w, time.Now(), 0, "inuse_space", "bytes", int64(memoryUsed()))
	}
	return errors.New("there is no profile of " + p.name)
}

// write writes a profile with one sample. The format is in github.com/google/pprof/proto/profile.proto:
// a message is a list of fields, and a field is its number, its type (0 is a number, 2 is bytes) and its
// value. Texts are numbers in a table.
func write(w io.Writer, start time.Time, took time.Duration, kind, unit string, value int64) error {
	var p message
	p.bytes(1, new(message).number(1, 1).number(2, 2))                        // The kind of value: type, unit.
	p.bytes(2, new(message).number(1, 1).number(2, value))                    // The sample: location, value.
	p.bytes(4, new(message).number(1, 1).bytes(4, new(message).number(1, 1))) // The location: id, line of function 1.
	p.bytes(5, new(message).number(1, 1).number(2, 3).number(3, 3))           // The function: id, name, name.
	for _, text := range []string{"", kind, unit, wholeProgram} {
		m := message(text)
		p.bytes(6, &m)
	}
	p.number(9, start.UnixNano())
	p.number(10, int64(took))
	_, err := w.Write(gzip(p))
	return err
}

type message []byte

func (m *message) number(field int, value int64) *message {
	m.varint(uint64(field) << 3)
	m.varint(uint64(value))
	return m
}

func (m *message) bytes(field int, value *message) *message {
	m.varint(uint64(field)<<3 | 2)
	m.varint(uint64(len(*value)))
	*m = append(*m, *value...)
	return m
}

func (m *message) varint(n uint64) {
	for n >= 0x80 {
		*m = append(*m, byte(n)|0x80)
		n >>= 7
	}
	*m = append(*m, byte(n))
}

// gzip packs a few bytes without making them smaller, which needs no compressor.
func gzip(data []byte) []byte {
	n := len(data)
	out := []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 255}              // The header: nothing is known.
	out = append(out, 1, byte(n), byte(n>>8), ^byte(n), ^byte(n>>8)) // The last block, stored as it is.
	out = append(out, data...)
	crc := ^uint32(0)
	for _, b := range data {
		crc ^= uint32(b)
		for range 8 {
			crc = crc>>1 ^ 0xedb88320*(crc&1)
		}
	}
	for _, x := range []uint32{^crc, uint32(n)} {
		out = append(out, byte(x), byte(x>>8), byte(x>>16), byte(x>>24))
	}
	return out
}
