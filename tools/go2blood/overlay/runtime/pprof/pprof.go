// Package pprof replaces Go's. Nothing is measured: the profiles are empty.
package pprof

import "io"

type Profile struct{ name string }

func NewProfile(name string) *Profile { return &Profile{name: name} }

func Lookup(name string) *Profile { return &Profile{name: name} }

func Profiles() []*Profile { return nil }

func (p *Profile) Name() string { return p.name }

func (p *Profile) Count() int { return 0 }

func (p *Profile) Add(value any, skip int) {}

func (p *Profile) Remove(value any) {}

func (p *Profile) WriteTo(w io.Writer, debug int) error { return nil }

func StartCPUProfile(w io.Writer) error { return nil }

func StopCPUProfile() {}

func WriteHeapProfile(w io.Writer) error { return nil }
