// Package front keeps the connection to the editor while language servers come and go.
//
// Nothing is ever freed, so a language server grows with every edit. When it is too large, the front starts
// another one, tells it what the editor has told the first one, and waits until it knows the project. From
// then on the editor's messages go there. docs/DESIGN.md describes what the processes say to each other.
//
// The front itself must not grow. So it uses the memory of a message again for the next one, and doesn't decode
// what it only passes on.
package front

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// WorkerName is the variable that makes a process one of the servers. It has the server's number.
	WorkerName = "BLOODY_TSC_SERVER"
	// RequestsPerServer is how many numbers for its own requests each server has, of the 31 bits that there
	// are. So the front knows which one an answer of the editor is for.
	RequestsPerServer = 1_000_000

	// What the front and the servers say to each other.
	MethodLarge     = "bloody/large"     // From a server: it wants to be replaced
	MethodDocuments = "bloody/documents" // To it: send MethodDocument for each open file, and then the answer
	MethodDocument  = "bloody/document"  // From it: the parameters of textDocument/didOpen
	MethodServe     = "bloody/serve"     // To its successor: the editor listens to you now
	MethodRetire    = "bloody/retire"    // To it: take back what you have registered

	// A server that needs longer than this to get ready, or to finish its requests, never will.
	patience = 5 * time.Minute

	ownID    = `"bloody/`
	replayID = ownID + `replay"`
	warmID   = ownID + `warm"`
	filesID  = ownID + `documents"`
	retireID = ownID + `retire"`
)

// What a new server must hear, besides `initialize` and the open files. Only the last of each counts.
var settings = []string{"custom/setLogVerbosity", "custom/setContentMapperContributions", "workspace/didChangeConfiguration"}

type server struct {
	number int
	cmd    *exec.Cmd
	in     io.WriteCloser
	done   chan struct{} // Closed when its last message has arrived.
	since  time.Time     // When it became the next or the old one
}

type front struct {
	args []string

	outMu sync.Mutex
	out   io.Writer

	mu sync.Mutex // Of everything below, and the order of the messages to the servers.
	// current gets the messages of the editor. next is getting ready. old only finishes its requests.
	current, next, old *server
	count              int
	// asked: current is telling next which files are open. What comes in after the question is in missed.
	asked      bool
	missed     []byte
	closing    bool
	initialize []byte
	settings   map[string][]byte // The parameters
	requests   map[string]*server
	// The last request for messages about a file: a server that has answered it knows the project.
	warm    []byte
	warming string // Its method

	readers []*reader // For the next server
	buffer  []byte    // For send
}

// Run is the language server for the editor. It reports the exit status of the last server, or false if none
// could be started.
func Run(ctx context.Context, args []string, in io.Reader, out io.Writer) (int, bool) {
	f := &front{args: args, out: out, settings: map[string][]byte{}, requests: map[string]*server{}}
	first, err := f.start()
	if err != nil {
		return 0, false
	}
	f.current = first
	go func() {
		f.readEditor(in)
		f.end()
	}()
	for {
		f.mu.Lock()
		s := f.current
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			f.end()
			<-s.done
			_ = s.cmd.Wait() // It may still write a profile.
			return 1, true
		case <-s.done:
		}
		f.mu.Lock()
		last := s == f.current
		f.mu.Unlock()
		if last {
			var status *exec.ExitError
			if err := s.cmd.Wait(); errors.As(err, &status) {
				return max(status.ExitCode(), 1), true
			}
			return 0, true
		}
	}
}

// end closes the input of the servers, which then end by themselves.
func (f *front) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closing = true
	for _, s := range []*server{f.current, f.next, f.old} {
		if s != nil {
			_ = s.in.Close()
		}
	}
}

func (f *front) start() (*server, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	s := &server{number: f.count % 2000, cmd: exec.Command(path, f.args...), done: make(chan struct{}), since: time.Now()}
	f.count++
	s.cmd.Env = append(os.Environ(), WorkerName+"="+strconv.Itoa(s.number))
	s.cmd.Stderr = os.Stderr
	if s.in, err = s.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := s.cmd.Start(); err != nil {
		return nil, err
	}
	go f.readServer(s, out)
	return s, nil
}

func (f *front) readEditor(in io.Reader) {
	r := newReader(in)
	for r.next() {
		m := parse(r.body())
		f.mu.Lock()
		f.fromEditor(r.message, m)
		f.mu.Unlock()
	}
}

func (f *front) fromEditor(raw []byte, m message) {
	if m.method == nil {
		// The answer to a question of a server. The first one has the numbers from 1 on, as always.
		n, _ := strconv.Atoi(strings.TrimPrefix(strings.Trim(string(m.id), `"`), "ts"))
		for _, s := range []*server{f.current, f.next, f.old} {
			if s != nil && s.number == n/RequestsPerServer {
				_, _ = s.in.Write(raw)
			}
		}
		return
	}
	method := string(m.method)
	switch {
	case m.id != nil && method != "initialize" && !contains(settings, method):
		f.requests[string(m.id)] = f.current
		if method == "textDocument/diagnostic" || strings.HasPrefix(method, "textDocument/") && f.warming != "textDocument/diagnostic" {
			f.warming = method
			f.warm = append(f.warm[:0], m.params...)
		}
		if method == "shutdown" {
			f.closing = true
		}
		_, _ = f.current.in.Write(raw)
		return
	case method == "$/cancelRequest" && f.old != nil:
		_, _ = f.old.in.Write(raw)
	case method == "initialize":
		f.initialize = bytes.Clone(m.params)
	case contains(settings, method) && string(m.params) != `{"settings":null}`:
		f.settings[method] = bytes.Clone(m.params)
	}
	if m.id != nil {
		f.requests[string(m.id)] = f.current
	}
	_, _ = f.current.in.Write(raw)
	// Everything that isn't a question may change what a server knows.
	switch {
	case method == "initialize" || method == "exit":
	case f.next == nil:
	case m.id != nil:
		f.replay(method)
	case f.asked:
		f.missed = append(f.missed, raw...)
	default:
		_, _ = f.next.in.Write(raw)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// reader returns one that has been used before if there is one.
func (f *front) reader(in io.Reader) *reader {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.readers) == 0 {
		return newReader(in)
	}
	r := f.readers[len(f.readers)-1]
	f.readers = f.readers[:len(f.readers)-1]
	r.r.Reset(in)
	return r
}

func (f *front) readServer(s *server, out io.Reader) {
	defer close(s.done)
	r := f.reader(out)
	for r.next() {
		m := parse(r.body())
		if m.method == nil {
			f.mu.Lock()
			own := bytes.HasPrefix(m.id, []byte(ownID))
			if own {
				f.answered(s, string(m.id))
			}
			f.mu.Unlock()
			if own {
				continue
			}
		} else if bytes.HasPrefix(m.method, []byte("bloody/")) {
			f.mu.Lock()
			if s == f.current && !f.closing {
				if string(m.method) == MethodLarge {
					f.replace()
				} else if f.next != nil {
					f.send(f.next, "", "textDocument/didOpen", m.params)
				}
			}
			f.mu.Unlock()
			continue
		}
		f.toEditor(r.message)
		if m.method == nil {
			f.mu.Lock()
			delete(f.requests, string(m.id))
			f.finish()
			f.mu.Unlock()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readers = append(f.readers, r)
	switch s {
	case f.next: // It could not do it. The current one asks again when it has grown further.
		f.next = nil
	case f.old:
		delete(f.requests, retireID)
		// The editor would wait for these forever. -32802: the server cancelled the request.
		for id, by := range f.requests {
			if by == s {
				answer := `{"jsonrpc":"2.0","id":` + id + `,"error":{"code":-32802,"message":"The language server ended."}}`
				f.toEditor([]byte(header(len(answer)) + answer))
				delete(f.requests, id)
			}
		}
		f.old = nil
	default:
		return // Run waits for it.
	}
	go func() { _ = s.cmd.Wait() }()
}

func (f *front) toEditor(raw []byte) {
	f.outMu.Lock()
	defer f.outMu.Unlock()
	_, _ = f.out.Write(raw)
}

// replace starts the successor of the current server.
func (f *front) replace() {
	if f.asked || f.next != nil || f.old != nil || f.warming == "" {
		for _, s := range []*server{f.next, f.old} {
			if s != nil && time.Since(s.since) > patience {
				_ = s.cmd.Process.Kill()
			}
		}
		return
	}
	next, err := f.start()
	if err != nil {
		return
	}
	f.next = next
	f.send(next, replayID, "initialize", f.initialize)
	f.send(next, "", "initialized", []byte("{}"))
	for _, method := range settings {
		f.replay(method)
	}
	f.asked = true
	f.send(f.current, filesID, MethodDocuments, null)
}

var null = []byte("null")

// answered is what happens when a server has done what the front asked for.
func (f *front) answered(s *server, id string) {
	switch {
	case f.closing:
	case id == filesID && s == f.current:
		f.asked = false
		if f.next != nil {
			_, _ = f.next.in.Write(f.missed)
			f.send(f.next, warmID, f.warming, f.warm)
		}
		f.missed = f.missed[:0]
	case id == warmID && s == f.next:
		f.current, f.next, f.old = f.next, nil, f.current
		f.old.since = time.Now()
		f.send(f.current, "", MethodServe, null)
		f.requests[retireID] = f.old
		f.send(f.old, retireID, MethodRetire, null)
	case id == retireID && s == f.old:
		delete(f.requests, id)
		f.finish()
	}
}

func (f *front) replay(method string) {
	params, ok := f.settings[method]
	if !ok {
		return
	}
	id := ""
	if method == "custom/setContentMapperContributions" {
		id = replayID
	}
	f.send(f.next, id, method, params)
}

// finish ends the old server when it has nothing more to do.
func (f *front) finish() {
	if f.old == nil {
		return
	}
	for _, by := range f.requests {
		if by == f.old {
			return
		}
	}
	_ = f.old.in.Close()
}

// send gives a server a message of the front. A request has an id, a notification has none.
func (f *front) send(s *server, id, method string, params []byte) {
	if id != "" {
		id = `"id":` + id + `,`
	}
	start := `{"jsonrpc":"2.0",` + id + `"method":"` + method + `","params":`
	b := append(f.buffer[:0], header(len(start)+len(params)+1)...)
	b = append(append(append(b, start...), params...), '}')
	_, _ = s.in.Write(b)
	f.buffer = b
}

func header(length int) string { return "Content-Length: " + strconv.Itoa(length) + "\r\n\r\n" }
