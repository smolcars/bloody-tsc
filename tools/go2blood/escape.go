package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// stays knows what Go's compiler keeps on the stack, because no pointer to it outlives its function
// (stays.txt, written by tools/escapes.sh). We keep the same things in the frame of a call: see
// rt/frame.blood. Whatever is not in the list goes to the heap.
type stays struct {
	files map[string]*fileStays
	tops  [][2]string // folders, and what they are called in the list
}

type fileStays struct {
	made  map[string]bool // "line:column" of what is made there and stays
	moved map[string]bool // "line:name" of the variables that go to the heap
	lines map[int]bool    // of the entries in made
}

func loadStays(file, src, goroot, modules string) (*stays, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	s := &stays{files: map[string]*fileStays{}, tops: [][2]string{{src, ""}, {filepath.Join(goroot, "src"), "std/"}, {modules, "mod/"}}}
	for line := range strings.Lines(string(text)) {
		words := strings.Fields(line)
		f := &fileStays{map[string]bool{}, map[string]bool{}, map[int]bool{}}
		s.files[words[0]] = f
		for _, w := range words[1:] {
			if at := w[1:]; w[0] == 'm' {
				f.moved[at] = true
			} else {
				f.made[at] = true
				n, _, _ := strings.Cut(at, ":")
				line, _ := strconv.Atoi(n)
				f.lines[line] = true
			}
		}
	}
	return s, nil
}

func (s *stays) file(name string) *fileStays {
	if f := s.files[name]; f != nil { // of a program that isn't in the list: see compare.sh
		return f
	}
	for _, top := range s.tops {
		if rest, ok := strings.CutPrefix(name, top[0]+"/"); ok {
			return s.files[top[1]+rest]
		}
	}
	return nil
}

// maxFrame is the most that one call may take, in units of 8 bytes. rt.frame needs it below 32,767.
const maxFrame = 4096

// room reserves memory in the frame of this function and gives its handle.
func (c *fn) room(bytes int64) (string, bool) {
	units := max(1, roundUp(bytes, 8)/8)
	if !c.framed || c.frame+units > maxFrame {
		return "", false
	}
	at := c.frame
	c.frame += units
	return plus("frame_.at", at), true
}

// openFrame is the start of a function that has a frame.
func (c *fn) openFrame() string {
	if c.frame == 0 {
		return ""
	}
	open := fmt.Sprintf("    let frame_ = rt.frame(%d)\n", c.frame)
	if c.bloodDefers {
		return open + "    defer { rt.unframe(frame_) }\n" // after the calls that Blood defers
	}
	c.ends = append(c.ends, "rt.unframe(frame_)")
	return open
}

// noFrame keeps what is made from now on out of the frame, until done is called. What Go says about the
// operands of go and defer is about a function that it makes for the call. Such a call can run after the
// function that has the frame, or there can be many of them.
func (c *fn) noFrame(yes bool) (done func()) {
	framed := c.framed
	c.framed = framed && !yes
	return func() { c.framed = framed }
}

// staysAt says if what is made at a position in the Go code ends with its function.
func (c *fn) staysAt(pos token.Pos) bool {
	if c.t.prog.stays == nil || !pos.IsValid() || !c.framed {
		return false
	}
	p := c.t.prog.Fset.Position(pos)
	f := c.t.prog.stays.file(p.Filename)
	return f != nil && f.made[fmt.Sprintf("%d:%d", p.Line, p.Column)]
}

// literalStays says the same of the environment of a literal. The body of a loop over a function is one too, and nothing
// may call it after the loop. Go says that it leaves, because Go doesn't know what the function does with it.
func (c *fn) literalStays(n ast.Node) bool {
	if _, ok := n.(*ast.RangeStmt); ok {
		return c.t.prog.stays != nil && c.framed
	}
	return c.staysAt(n.Pos())
}

// variableStays says the same of a variable that needs an address.
func (c *fn) variableStays(v *types.Var) bool {
	if c.t.prog.stays == nil || !c.framed || c.vars.implicit[v] || !v.Pos().IsValid() {
		return false
	}
	p := c.t.prog.Fset.Position(v.Pos())
	f := c.t.prog.stays.file(p.Filename)
	// Only literals point to a variable whose address isn't taken, so it leaves with one of them.
	if f == nil || c.vars.pointed[v] && f.moved[fmt.Sprintf("%d:%s", p.Line, v.Name())] {
		return false
	}
	// Go may copy a variable into a literal where we share it. Then a literal that stays keeps it.
	for _, lit := range c.vars.in[v] {
		if !c.literalStays(lit) {
			return false
		}
	}
	// Nothing is said about a generic function that Go never compiled.
	if len(c.subst) > 0 {
		first, last := p.Line, c.t.prog.Fset.Position(c.top.end).Line
		for line := first; line <= last; line++ {
			if f.lines[line] {
				return true
			}
		}
		return false
	}
	return true
}

// boxedAt writes the creation of a variable with an address: in the frame if it stays, else in the heap.
func (c *fn) boxedAt(value string, typ types.Type, stay bool) string {
	if stay {
		size, _ := c.t.sizeof(typ)
		if room, ok := c.room(size); ok {
			return c.boxedIn(room, value, typ)
		}
	}
	return c.boxed(value, typ)
}

func (c *fn) boxedIn(room, value string, typ types.Type) string {
	if s := c.t.structOf(typ); s != nil {
		s.needNew = true
		name := c.tempName()
		return fmt.Sprintf("{ let %s = %sPtr { h: %s }; %s.set_(%s); %s }", name, s.qualified(), room, name, value, name)
	}
	return fmt.Sprintf("rt.Ptr.at<%s>(%s, %s)", c.t.typ(typ), room, value)
}

// variable writes the creation of a Go variable that needs an address. It has one place in the frame,
// also when a loop makes it many times.
func (c *fn) variable(l *local, value string) string {
	if l.stays && l.room == "" {
		size, _ := c.t.sizeof(l.typ)
		l.room, l.stays = c.room(size)
	}
	if l.stays {
		return c.boxedIn(l.room, value, l.typ)
	}
	return c.boxed(value, l.typ)
}

// constSize is the number of bytes of make([]T, n) for a constant n, or -1.
func (c *fn) constSize(e *ast.CallExpr, elem types.Type) int64 {
	v := c.constOf(e.Args[len(e.Args)-1])
	if v == nil {
		return -1
	}
	n, err := strconv.ParseInt(v.ExactString(), 10, 32)
	size, _ := c.t.sizeof(elem)
	if err != nil || n < 0 || n*size > maxFrame*8 {
		return -1
	}
	return n * size
}
