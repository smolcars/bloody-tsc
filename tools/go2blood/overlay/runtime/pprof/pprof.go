// Package pprof replaces Go's. Nothing is measured, and who asks for a profile gets an error.
package pprof

import (
	"errors"
	"io"
)

var errNoProfiles = errors.New("profiling is not supported yet")

type Profile struct{ name string }

func NewProfile(name string) *Profile { return &Profile{name: name} }

func Lookup(name string) *Profile { return &Profile{name: name} }

func Profiles() []*Profile { return nil }

func (p *Profile) Name() string { return p.name }

func (p *Profile) Count() int { return 0 }

func (p *Profile) Add(value any, skip int) {}

func (p *Profile) Remove(value any) {}

func (p *Profile) WriteTo(w io.Writer, debug int) error { return errNoProfiles }

func StartCPUProfile(w io.Writer) error { return errNoProfiles }

func StopCPUProfile() {}

func WriteHeapProfile(w io.Writer) error { return errNoProfiles }
