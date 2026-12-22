// Package godebug replaces Go's: every setting has its default.
package godebug

type Setting struct{ name string }

func New(name string) *Setting { return &Setting{name: name} }

func (s *Setting) Name() string {
	if s.name != "" && s.name[0] == '#' {
		return s.name[1:]
	}
	return s.name
}

func (s *Setting) Undocumented() bool { return s.name != "" && s.name[0] == '#' }

func (s *Setting) String() string { return s.Name() + "=" }

func (s *Setting) Value() string { return "" }

func (s *Setting) IncNonDefault() {}
