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
	MethodKeep      = "bloody/keep"      // From it: it can't be replaced now
	MethodServe     = "bloody/serve"     // To its successor: the editor listens to you now, so register what you need
	MethodRetire    = "bloody/retire"    // To it: take back what you have registered
	MethodPause     = "bloody/pause"     // From a server: send this back, so that it knows what came before. See lsp/picture.go.

	// A server that needs longer than this to get ready, or to finish its requests, never will.
	patience = 5 * time.Minute
)

// What a new server must hear, besides `initialize` and the open files. Only the last of each counts.
var settings = []string{"custom/setLogVerbosity", "custom/setContentMapperContributions", "workspace/didChangeConfiguration"}

type server struct {
	number int
	cmd    *exec.Cmd
	since  time.Time // When it became the next or the old one
	reader *reader

	mu      sync.Mutex
	pending []byte // What it still has to get
	writing []byte // What it gets now. The two take turns.
	closed  bool   // Nothing more will come.
	wake    chan struct{}
	writer  sync.WaitGroup
}

// write never waits. A server that doesn't read must not stop the others.
func (s *server) write(raw []byte) {
	s.mu.Lock()
	if !s.closed {
		s.pending = append(s.pending, raw...)
	}
	s.mu.Unlock()
	s.signal()
}

// close closes the server's input when it has got everything. It then ends by itself.
func (s *server) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.signal()
}

func (s *server) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// writeAll is the only one that waits for the server to read.
func (s *server) writeAll(in io.WriteCloser) {
	defer s.writer.Done()
	defer in.Close()
	for range s.wake {
		s.mu.Lock()
		s.writing, s.pending = s.pending, s.writing[:0]
		closed := s.closed
		s.mu.Unlock()
		if _, err := in.Write(s.writing); err != nil || closed {
			return
		}
	}
}

type front struct {
	args []string
	own  string // How the ids of the front's own requests start

	outMu sync.Mutex
	out   io.Writer

	last chan *server // Gets the current server when it has ended.

	mu sync.Mutex // Of everything below, and the order of the messages to the servers.
	// current gets the messages of the editor. next is getting ready. old only finishes its requests.
	current, next, old *server
	number             int // Of the next one that starts
	// asked: current is telling next which files are open. What comes in after the question is in missed.
	asked      bool
	missed     []byte
	retiring   bool // old has not taken back yet what it has registered.
	closing    bool
	initialize []byte
	settings   map[string][]byte // The parameters
	requests   map[string]*server
	// The last request for messages about a file: a server that has answered it knows the project.
	warm    []byte
	warming string // Its method

	free   []*server // Have ended. The next ones use their memory.
	buffer []byte    // For send
}

// Run is the language server for the editor. It reports the exit status of the last server, or false if none
// could be started.
func Run(ctx context.Context, args []string, in io.Reader, out io.Writer) (int, bool) {
	f := &front{
		args: args, out: out, last: make(chan *server, 1), settings: map[string][]byte{}, requests: map[string]*server{},
		own: `"bloody-` + strconv.FormatInt(time.Now().UnixNano(), 36) + "/",
	}
	f.mu.Lock()
	first, err := f.start()
	f.current = first
	f.mu.Unlock()
	if err != nil {
		return 0, false
	}
	go func() {
		f.readEditor(in)
		f.end()
	}()
	var last *server
	select {
	case last = <-f.last:
	case <-ctx.Done():
		f.end()
		last = <-f.last // It may still write a profile.
	}
	err = last.cmd.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kill(f.next)
	f.kill(f.old)
	var status *exec.ExitError
	if errors.As(err, &status) {
		return max(status.ExitCode(), 1), true
	}
	return 0, true
}

func (f *front) kill(s *server) {
	if s != nil {
		_ = s.cmd.Process.Kill()
		s.close() // A copy of the process ends by itself then.
	}
}

func (f *front) end() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closing = true
	for _, s := range []*server{f.current, f.next, f.old} {
		if s != nil {
			s.close()
		}
	}
}

func (f *front) start() (*server, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	number := f.number
	f.number = max(1, (number+1)%2000) // Only the first one is 0.
	cmd := exec.Command(path, f.args...)
	cmd.Env = append(os.Environ(), WorkerName+"="+strconv.Itoa(number))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var s *server
	if n := len(f.free); n > 0 {
		s = f.free[n-1]
		f.free = f.free[:n-1]
		s.pending, s.closed = s.pending[:0], false
		s.reader.r.Reset(out)
	} else {
		s = &server{reader: newReader(out), wake: make(chan struct{}, 1)}
	}
	s.number, s.cmd, s.since = number, cmd, time.Now()
	s.writer.Add(1)
	go s.writeAll(in)
	go f.readServer(s)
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
	// The server knows what to do about something that isn't a message.
	f.mu.Lock()
	f.current.write(r.message)
	f.mu.Unlock()
}

func (f *front) fromEditor(raw []byte, m message) {
	if m.method == nil {
		// The answer to a question of a server. The first one has the numbers from 1 on, as always.
		n, _ := strconv.Atoi(strings.TrimPrefix(strings.Trim(key(m.id), `"`), "ts"))
		for _, s := range []*server{f.current, f.next, f.old} {
			if s != nil && s.number == n/RequestsPerServer {
				s.write(raw)
			}
		}
		return
	}
	method := string(m.method)
	if m.id != nil {
		f.requests[key(m.id)] = f.current
	}
	if method == "shutdown" || method == "exit" {
		f.closing = true
		f.abandon()
	}
	switch {
	case m.id != nil && method != "initialize" && !contains(settings, method):
		if method == "textDocument/diagnostic" || strings.HasPrefix(method, "textDocument/") && f.warming != "textDocument/diagnostic" {
			f.warming = method
			f.warm = append(f.warm[:0], m.params...)
		}
		if method == "custom/initializeAPISession" {
			f.abandon() // The other program will be connected to this process.
		}
		f.current.write(raw)
		return
	case method == "$/cancelRequest" && f.old != nil:
		f.old.write(raw)
	case method == "initialize":
		f.initialize = bytes.Clone(m.params)
	case contains(settings, method) && (method != "workspace/didChangeConfiguration" || hasSettings(m.params)):
		f.settings[method] = append(f.settings[method][:0], m.params...)
	}
	f.current.write(raw)
	// Everything that isn't a question may change what a server knows.
	switch {
	case method == "initialize" || method == "exit":
	case f.next == nil:
	case m.id != nil:
		f.replay(method)
	case f.asked:
		f.missed = append(f.missed, raw...)
	default:
		f.next.write(raw)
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

// key is the id of a request. The answer can have another spelling of the same text.
func key(id []byte) string { return string(plain(id)) }

func (f *front) readServer(s *server) {
	for s.reader.next() {
		m := parse(s.reader.body())
		if m.method == nil && bytes.HasPrefix(m.id, []byte(f.own)) || bytes.HasPrefix(m.method, []byte("bloody/")) {
			f.mu.Lock()
			f.fromServer(s, m)
			f.mu.Unlock()
			continue
		}
		if m.method == nil {
			f.mu.Lock()
			delete(f.requests, key(m.id))
			f.finish()
			f.mu.Unlock()
		}
		f.toEditor(s.reader.message)
	}
	s.close()
	f.mu.Lock()
	var unanswered []byte
	switch s {
	case f.current:
		f.closing = true
		f.mu.Unlock()
		f.last <- s
		return
	case f.next: // It could not do it. The current one asks again when it has grown further.
		f.next = nil
	case f.old:
		f.old, f.retiring = nil, false
		// The editor would wait for these forever. -32802: the server cancelled the request.
		for id, by := range f.requests {
			if by == s {
				answer := `{"jsonrpc":"2.0","id":` + id + `,"error":{"code":-32802,"message":"The language server ended."}}`
				unanswered = append(append(unanswered, header(len(answer))...), answer...)
				delete(f.requests, id)
			}
		}
	}
	f.mu.Unlock()
	f.toEditor(unanswered)
	s.writer.Wait()
	_ = s.cmd.Wait()
	f.mu.Lock()
	f.free = append(f.free, s)
	f.mu.Unlock()
}

func (f *front) toEditor(raw []byte) {
	f.outMu.Lock()
	defer f.outMu.Unlock()
	_, _ = f.out.Write(raw)
}

// fromServer is for what a server says to the front, and not to the editor.
func (f *front) fromServer(s *server, m message) {
	if f.closing {
		return
	}
	what := string(m.method)
	if m.method == nil {
		what = strings.Trim(string(m.id[len(f.own):]), `"`)
	}
	switch {
	case what == MethodPause:
		f.send(s, "", MethodPause, nil)
	case what == MethodLarge && s == f.current:
		f.replace()
	case what == MethodKeep && s == f.current:
		f.abandon()
	case what == MethodDocument && s == f.current && f.next != nil:
		f.send(f.next, "", "textDocument/didOpen", m.params)
	case what == MethodDocuments && s == f.current: // These are all.
		f.asked = false
		if f.next != nil {
			f.next.write(f.missed)
			method, params := f.warming, f.warm
			if method == "" {
				method, params = MethodDocuments, nil // Any question will do.
			}
			f.send(f.next, warm, method, params)
		}
		f.missed = f.missed[:0]
	case what == warm && s == f.next:
		f.current, f.next, f.old, f.retiring = f.next, nil, f.current, true
		f.old.since = time.Now()
		f.send(f.current, MethodServe, MethodServe, nil)
	case what == MethodServe && s == f.current && f.old != nil && m.err == nil:
		// Now, so that there is always somebody who hears about files that change.
		f.send(f.old, MethodRetire, MethodRetire, nil)
	case (what == MethodServe || what == MethodRetire) && f.old != nil:
		// If the editor has refused what the current server registers, what the old one has registered stays.
		f.retiring = false
		f.finish()
	}
}

// The ids of requests that aren't called like their method.
const (
	warm   = "warm"
	replay = "replay"
)

// replace starts the successor of the current server.
func (f *front) replace() {
	if f.asked || f.next != nil || f.old != nil || f.initialize == nil {
		for _, s := range []*server{f.next, f.old} {
			if s != nil && time.Since(s.since) > patience {
				f.kill(s)
			}
		}
		return
	}
	next, err := f.start()
	if err != nil {
		return
	}
	f.next = next
	f.send(next, replay, "initialize", f.initialize)
	f.send(next, "", "initialized", []byte("{}"))
	for _, method := range settings {
		f.replay(method)
	}
	f.asked = true
	f.send(f.current, MethodDocuments, MethodDocuments, nil)
}

// abandon stops the replacement that is going on. The current server asks for another one later.
func (f *front) abandon() {
	f.kill(f.next)
	f.next = nil
}

func (f *front) replay(method string) {
	params, ok := f.settings[method]
	if !ok {
		return
	}
	id := ""
	if method == "custom/setContentMapperContributions" {
		id = replay
	}
	f.send(f.next, id, method, params)
}

// finish ends the old server when it has nothing more to do.
func (f *front) finish() {
	if f.old == nil || f.retiring {
		return
	}
	for _, by := range f.requests {
		if by == f.old {
			return
		}
	}
	f.old.close()
}

// send gives a server a message of the front. A request has an id, a notification has none.
func (f *front) send(s *server, id, method string, params []byte) {
	if len(params) == 0 {
		params = []byte("null")
	}
	if id != "" {
		id = `"id":` + f.own + id + `",`
	}
	start := `{"jsonrpc":"2.0",` + id + `"method":"` + method + `","params":`
	b := append(f.buffer[:0], header(len(start)+len(params)+1)...)
	b = append(append(append(b, start...), params...), '}')
	s.write(b)
	f.buffer = b
}

func header(length int) string { return "Content-Length: " + strconv.Itoa(length) + "\r\n\r\n" }
