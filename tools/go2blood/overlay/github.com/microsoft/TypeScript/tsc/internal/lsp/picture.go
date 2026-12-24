package lsp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/jsonrpc"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/front"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/lsproto"
	"golang.org/x/sync/errgroup"
)

// A server that is too large doesn't have to be replaced by one that starts from nothing. When it knows the project and has
// nothing to do for a moment, its process stops for good: that is the picture. A copy of the process goes on, and the two
// share all memory that neither of them changes. When the copy has grown too much, it tells the next copy what is
// different now, and ends. docs/DESIGN.md has the whole story.

const (
	// So many bytes may a server grow over its picture.
	mostGrowth = 1 << 27
	// When more files than this have changed, there has to be a new picture.
	manyFiles = 1000
	// The goroutines of `loops`
	loopCount = 4
)

const methodInherit = "bloody/inherit"

var errPaused = errors.New("the server stands still")

//blood:rt.fork
func fork() int

//blood:rt.exit_now
func exitNow(code int)

var picture = struct {
	possible bool
	growth   uint64
	copies   int       // How many there have been
	next     *os.File  // To the next copy. nil in a server that has no picture.
	paused   bool      // The reader has read MethodPause.
	verdict  chan bool // Whether it was a good moment
	others   int       // What `goroutines` returns when there is nothing to do and the loops don't run
	editor   int       // Its process, or 0
	watch    func(editor int)

	// self.mu guards these.
	size    uint64 // Of the heap in the picture, or 0
	knows   int    // What `Knows` said then
	asked   bool   // MethodPause is on its way.
	refused bool   // The last time it was no good moment.
	told    bool   // The editor and this server have said something to each other that the next copy wouldn't know.
	changed []*fileChange
}{possible: runtime.GOOS != "windows", growth: mostGrowth, verdict: make(chan bool)}

// fileChange is what happened to a file since the picture: the first and the last thing.
type fileChange struct {
	Uri         lsproto.DocumentUri
	First, Last lsproto.FileChangeType
}

// sum is both together.
func (c *fileChange) sum() lsproto.FileChangeType {
	switch {
	case c.Last == lsproto.FileChangeTypeDeleted:
		return c.Last
	case c.First == lsproto.FileChangeTypeCreated:
		return c.First
	}
	return lsproto.FileChangeTypeChanged
}

// inheritance is what a server tells the next copy.
type inheritance struct {
	Requests  int32 // The number of the last one to the editor
	Documents []*lsproto.TextDocumentItem
	Changed   []*fileChange
}

//overlay:was run
func (s *Server) Run(ctx context.Context) error {
	if !HasFront() {
		return s.run(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.backgroundCtx = ctx
	picture.others = s.goroutines()
	err := s.loops(ctx)
	for errors.Is(err, errPaused) {
		s.standStill(ctx)
		err = s.loops(ctx)
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if picture.next != nil {
		// The main goroutine isn't in this process. It would do the same.
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	return err
}

// loops is what Go's Run does.
func (s *Server) loops(ctx context.Context) error {
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.dispatchLoop(ctx) })
	g.Go(func() error { return s.writeLoop(ctx) })
	end := make(chan error, 1)
	g.Go(func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-end:
			return err
		}
	})
	go func() { end <- s.readLoop(ctx) }()
	return g.Wait()
}

// read stops the loops after MethodPause, if that was a good moment.
//
//overlay:was readNext
func (s *Server) read() (*lsproto.Message, error) {
	if picture.paused {
		picture.paused = false
		if <-picture.verdict {
			return nil, errPaused
		}
	}
	msg, err := s.readNext()
	if err == nil && msg.Kind == jsonrpc.MessageKindNotification && msg.AsRequest().Method == front.MethodPause {
		picture.paused = true
	}
	return msg, err
}

// pause comes after everything that the editor has said before. The reader waits for the verdict.
func (s *Server) pause() {
	good := s.isQuiet(loopCount)
	if !good {
		self.mu.Lock()
		picture.asked, picture.refused = false, true
		self.mu.Unlock()
	}
	picture.verdict <- good
}

// goroutines returns how many there are, without those of this server that never end.
func (s *Server) goroutines() int {
	n := runtime.NumGoroutine()
	for _, there := range []bool{time.TimersRun(), s.projectProgress != nil, picture.editor > 0} {
		if there {
			n--
		}
	}
	return n
}

// isQuiet reports whether this server has nothing to do and waits for nobody.
func (s *Server) isQuiet(loops int) bool {
	if loops > 0 && s.telemetryEnabled {
		loops++
	}
	for range 20 {
		s.pendingServerRequestsMu.Lock()
		waits := len(s.pendingServerRequests) > 0
		s.pendingServerRequestsMu.Unlock()
		self.mu.Lock()
		waits = waits || self.shown != "" || self.waiting.Load() || self.retired.Load()
		self.mu.Unlock()
		if waits {
			return false
		}
		if s.goroutines() == picture.others+loops && len(s.outgoingQueue.idle) == 1 {
			return true
		}
		time.Sleep(time.Millisecond) // The last request is answered, but its goroutine is still there.
	}
	return false
}

// knowsMore reports whether this server knows much that isn't in the picture. Every copy would have to find it out again.
func (s *Server) knowsMore() bool { return s.session.Knows() > picture.knows/8*9 }

// wantPause asks the front for a good moment to take the picture, or to end because of the size. It reports whether that
// will help. The caller holds self.mu.
func (s *Server) wantPause(size uint64, more bool) bool {
	if picture.asked {
		return true
	}
	if !picture.possible || picture.size > 0 && size <= picture.size+picture.growth && !more || picture.refused && size > self.limit {
		return false
	}
	picture.asked = true
	_ = s.sendNow((&lsproto.RequestMessage{Method: front.MethodPause}).Message())
	return true
}

// standStill is between the ends of the loops and their next start, which can be in another process.
func (s *Server) standStill(ctx context.Context) {
	s.session.Pause()
	if s.isQuiet(0) {
		if picture.size == 0 || picture.told || s.knowsMore() {
			s.takePicture()
		} else {
			s.leave(ctx)
		}
	}
	s.session.StartPerformanceTelemetry()
	picture.asked, picture.refused = false, false
}

// takePicture returns in a copy of this process. This one waits for the end of the last copy.
func (s *Server) takePicture() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	picture.size, picture.knows, picture.told, picture.changed = m.HeapInuse, s.session.Knows(), false, nil
	time.StopTimers()
	before := picture.next // Of the picture that this process is a copy of
	var from *os.File      // What the last copy has said to the next one
	var last *os.Process
	for {
		in, out, err := os.Pipe()
		pid := -1
		if err == nil {
			picture.copies++
			pid = fork()
		}
		switch {
		case pid == 0:
			_ = in.Close()
			if before != nil {
				_ = before.Close()
			}
			picture.next = out
			if from != nil {
				s.r = ToReader(io.MultiReader(from, os.Stdin))
			}
			s.wakeUp()
			return
		case pid < 0 && last == nil:
			picture.possible = false
			time.StartTimers(false)
			return
		case pid < 0:
			fmt.Fprintln(os.Stderr, "cannot start another process")
			os.Exit(1)
		}
		_ = out.Close()
		if last != nil {
			_ = from.Close()
			_, _ = last.Wait()
		}
		from = in
		if last, err = os.FindProcess(pid); err != nil {
			os.Exit(1)
		}
		// The first byte means that there will be a next copy.
		if n, _ := in.Read(make([]byte, 1)); n == 0 {
			state, err := last.Wait()
			if err != nil || state.ExitCode() < 0 {
				os.Exit(1)
			}
			os.Exit(state.ExitCode())
		}
	}
}

// wakeUp starts in the copy the goroutines that are always there.
func (s *Server) wakeUp() {
	time.StartTimers(true)
	if s.projectProgress != nil {
		s.projectProgress = newProjectLoadingProgress(s, s.progressDelay)
	}
	if picture.editor > 0 {
		picture.watch(picture.editor)
	}
	picture.others = s.goroutines()
}

// leave ends this process and lets the next copy go on. It returns if there can't be one.
func (s *Server) leave(ctx context.Context) {
	all := &inheritance{Requests: s.clientSeq.Load(), Changed: picture.changed}
	for _, d := range self.documents {
		if text, version, ok := s.session.OpenFile(ctx, d.uri); ok {
			all.Documents = append(all.Documents, &lsproto.TextDocumentItem{Uri: d.uri, LanguageId: d.language, Version: version, Text: text})
		}
	}
	_, err := picture.next.Write([]byte{1})
	if err == nil {
		err = ToWriter(picture.next).Write((&lsproto.RequestMessage{Method: methodInherit, Params: all}).Message())
	}
	if err == nil {
		_, err = picture.next.Write(s.r.(*lspReader).r.Rest())
	}
	if err == nil {
		// The next copy waits until the pipe is closed, and by then this memory is free.
		exitNow(0)
	}
	picture.possible = false
}

// inherit is the first thing that a copy hears if it isn't the first one.
func (s *Server) inherit(ctx context.Context, req *lsproto.RequestMessage) error {
	all, err := req.UnmarshalParams[*inheritance]()
	if err != nil {
		return err
	}
	s.clientSeq.Store(all.Requests)
	closed := slices.Clone(self.documents)
	for _, d := range all.Documents {
		if i := slices.IndexFunc(closed, func(c document) bool { return c.uri == d.Uri }); i >= 0 {
			language := closed[i].language
			closed = slices.Delete(closed, i, i+1)
			if language == d.LanguageId {
				if text, version, ok := s.session.OpenFile(ctx, d.Uri); !ok || text != d.Text || version != d.Version {
					s.session.DidChangeFile(ctx, d.Uri, d.Version, []lsproto.TextDocumentContentChangePartialOrWholeDocument{
						{WholeDocument: &lsproto.TextDocumentContentChangeWholeDocument{Text: d.Text}},
					})
				}
				continue
			}
			if err := s.closeDocument(ctx, d.Uri); err != nil {
				return err
			}
		}
		if err := s.handleDidOpen(ctx, &lsproto.DidOpenTextDocumentParams{TextDocument: d}); err != nil {
			return err
		}
	}
	for _, d := range closed { // After the others were opened: a project without open files is forgotten.
		if err := s.closeDocument(ctx, d.uri); err != nil {
			return err
		}
	}
	if len(all.Changed) > 0 {
		picture.changed = all.Changed
		var changes []*lsproto.FileEvent
		for _, c := range all.Changed {
			changes = append(changes, &lsproto.FileEvent{Uri: c.Uri, Type: c.sum()})
		}
		s.session.TakeOver(ctx, changes)
	}
	return nil
}

func (s *Server) closeDocument(ctx context.Context, uri lsproto.DocumentUri) error {
	return s.handleDidClose(ctx, &lsproto.DidCloseTextDocumentParams{TextDocument: lsproto.TextDocumentIdentifier{Uri: uri}})
}

// noteChange keeps what has happened to a file for the next copy.
func noteChange(uri lsproto.DocumentUri, change lsproto.FileChangeType) {
	self.mu.Lock()
	defer self.mu.Unlock()
	if picture.size == 0 || picture.told {
		return
	}
	for _, c := range picture.changed {
		if c.Uri == uri {
			c.Last = change
			return
		}
	}
	picture.changed = append(picture.changed, &fileChange{uri, change, change})
	picture.told = len(picture.changed) > manyFiles
}

//overlay:was didChangeWatchedFiles
func (s *Server) handleDidChangeWatchedFiles(ctx context.Context, params *lsproto.DidChangeWatchedFilesParams) error {
	for _, c := range params.Changes {
		noteChange(c.Uri, c.Type)
	}
	return s.didChangeWatchedFiles(ctx, params)
}

//overlay:was didSave
func (s *Server) handleDidSave(ctx context.Context, params *lsproto.DidSaveTextDocumentParams) error {
	noteChange(params.TextDocument.Uri, lsproto.FileChangeTypeChanged)
	return s.didSave(ctx, params)
}
