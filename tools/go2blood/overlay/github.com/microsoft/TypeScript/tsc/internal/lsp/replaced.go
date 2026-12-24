package lsp

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/json"
	"github.com/microsoft/TypeScript/tsc/internal/jsonrpc"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/front"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/lsproto"
)

// What a language server does that can be replaced by another one: see the package front.

// For tests: how many bytes are too many, and how many more than in the picture. With 0 there is no picture.
const (
	limitName  = "BLOODY_TSC_SERVER_LIMIT"
	growthName = "BLOODY_TSC_SERVER_GROWTH"
)

const (
	leastLimit = 1 << 29
	// With fewer edits than this, most of the memory is in use: another server would need it too.
	leastEdits = 16
)

var self = struct {
	number int // 0 for the first one, -1 without a front
	// waiting: this server gets ready, and the editor still talks to another one.
	waiting, retired atomic.Bool

	mu         sync.Mutex
	documents  []document
	registered []*lsproto.Registration // With the editor, or while this server waits, to be
	hidden     string                  // The token of a progress that the editor doesn't hear about
	shown      string                  // The token of one that it waits for the end of
	edits      int
	limit      uint64
}{number: serverNumber()}

type document struct {
	uri      lsproto.DocumentUri
	language lsproto.LanguageKind
}

func serverNumber() int {
	n, err := strconv.Atoi(os.Getenv(front.WorkerName))
	os.Unsetenv(front.WorkerName)
	if err != nil {
		return -1
	}
	return n
}

// HasFront reports whether this process is one of the servers behind a front.
func HasFront() bool { return self.number >= 0 }

//overlay:was newServer
func NewServer(opts *ServerOptions) *Server {
	if picture.watch = opts.SetParentProcessID; picture.watch != nil {
		opts.SetParentProcessID = func(editor int) {
			if editor > 0 {
				picture.editor = editor
			}
			picture.watch(editor)
		}
	}
	s := newServer(opts)
	if HasFront() {
		s.clientSeq.Store(int32(self.number * front.RequestsPerServer))
		self.waiting.Store(self.number > 0)
		if n, err := strconv.ParseUint(os.Getenv(growthName), 10, 64); err == nil {
			picture.growth = n
			picture.possible = picture.possible && n > 0
		}
	}
	return s
}

//overlay:was handle
func (s *Server) handleRequestOrNotification(ctx context.Context, req *lsproto.RequestMessage) (func() error, error) {
	if !HasFront() {
		return s.handle(ctx, req)
	}
	switch req.Method {
	case front.MethodDocuments:
		return nil, s.sendDocuments(ctx, req)
	case front.MethodServe:
		return s.serve(ctx, req)
	case front.MethodRetire:
		return s.retire(ctx, req)
	case front.MethodPause:
		s.pause()
		return nil, nil
	case methodInherit:
		return nil, s.inherit(ctx, req)
	case lsproto.MethodWorkspaceDidChangeConfiguration, lsproto.MethodSetTrace, lsproto.MethodCustomSetLogVerbosity, lsproto.MethodCustomSetContentMapperContributions:
		self.mu.Lock()
		picture.told = true
		self.mu.Unlock()
	}
	work, err := s.handle(ctx, req)
	if err != nil || !strings.HasPrefix(string(req.Method), "textDocument/") {
		return work, err
	}
	if work == nil {
		s.checkSize(req.ID != nil)
		return nil, nil
	}
	return func() error {
		defer s.checkSize(true)
		return work()
	}, nil
}

//overlay:was didOpen
func (s *Server) handleDidOpen(ctx context.Context, params *lsproto.DidOpenTextDocumentParams) error {
	if HasFront() {
		self.mu.Lock()
		self.documents = append(self.documents, document{params.TextDocument.Uri, params.TextDocument.LanguageId})
		self.mu.Unlock()
	}
	return s.didOpen(ctx, params)
}

//overlay:was didChange
func (s *Server) handleDidChange(ctx context.Context, params *lsproto.DidChangeTextDocumentParams) error {
	self.mu.Lock()
	self.edits++
	self.mu.Unlock()
	return s.didChange(ctx, params)
}

//overlay:was didClose
func (s *Server) handleDidClose(ctx context.Context, params *lsproto.DidCloseTextDocumentParams) error {
	self.mu.Lock()
	self.documents = slices.DeleteFunc(self.documents, func(d document) bool { return d.uri == params.TextDocument.Uri })
	self.mu.Unlock()
	return s.didClose(ctx, params)
}

func (s *Server) sendDocuments(ctx context.Context, req *lsproto.RequestMessage) error {
	if s.hasClients() {
		if err := s.sendNow((&lsproto.RequestMessage{Method: front.MethodKeep}).Message()); err != nil {
			return err
		}
		return s.sendResult(req.ID, true)
	}
	for _, d := range self.documents {
		text, version, ok := s.session.OpenFile(ctx, d.uri)
		if !ok {
			continue
		}
		err := s.sendNow((&lsproto.RequestMessage{Method: front.MethodDocument, Params: &lsproto.DidOpenTextDocumentParams{
			TextDocument: &lsproto.TextDocumentItem{Uri: d.uri, LanguageId: d.language, Version: version, Text: text},
		}}).Message())
		if err != nil {
			return err
		}
	}
	return s.sendResult(req.ID, true)
}

// serve is when the editor's messages start to come here. The editor hears about what this server has registered only
// now: if it had ended before, nobody could have taken that back. The answer to the front comes after the editor's.
func (s *Server) serve(ctx context.Context, req *lsproto.RequestMessage) (func() error, error) {
	self.mu.Lock()
	defer self.mu.Unlock()
	self.waiting.Store(false)
	if len(self.registered) == 0 {
		return nil, s.sendResult(req.ID, true)
	}
	id := s.nextID()
	answer := make(chan *lsproto.ResponseMessage, 1)
	s.pendingServerRequestsMu.Lock()
	s.pendingServerRequests[*id] = answer
	s.pendingServerRequestsMu.Unlock()
	params := &lsproto.RegistrationParams{Registrations: slices.Clone(self.registered)} // It's written later.
	if err := s.sendNow(lsproto.ClientRegisterCapabilityInfo.NewRequestMessage(id, params).Message()); err != nil {
		return nil, err
	}
	return func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case a := <-answer:
			if a.Error != nil {
				return errors.New("the editor refuses: " + a.Error.String())
			}
		}
		return s.sendResult(req.ID, true)
	}, nil
}

// waitForEditor waits until the editor has answered everything. It may do later what it's asked.
func (s *Server) waitForEditor(ctx context.Context) {
	for ctx.Err() == nil {
		s.pendingServerRequestsMu.Lock()
		n := len(s.pendingServerRequests)
		s.pendingServerRequestsMu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// retire takes back what this server has registered with the editor. The next one has registered its own by now.
func (s *Server) retire(ctx context.Context, req *lsproto.RequestMessage) (func() error, error) {
	self.mu.Lock()
	defer self.mu.Unlock()
	self.retired.Store(true)
	// This process may end before the work does that the editor shows.
	if token := self.shown; token != "" {
		err := s.sendNow(lsproto.ProgressInfo.NewNotificationMessage(&lsproto.ProgressParams{
			Token: lsproto.IntegerOrString{String: &token},
			Value: lsproto.WorkDoneProgressBeginOrReportOrEnd{End: &lsproto.WorkDoneProgressEnd{}},
		}).Message())
		if err != nil {
			return nil, err
		}
	}
	return func() error {
		s.waitForEditor(ctx)
		if err := s.unregister(); err != nil {
			return err
		}
		return s.sendResult(req.ID, true)
	}, nil
}

func (s *Server) unregister() error {
	self.mu.Lock()
	defer self.mu.Unlock()
	if len(self.registered) == 0 {
		return nil
	}
	params := &lsproto.UnregistrationParams{}
	for _, r := range self.registered {
		// A registration has its method only in its options.
		var text struct {
			Method string `json:"method"`
		}
		if data, err := json.Marshal(r); err == nil && json.Unmarshal(data, &text) == nil {
			params.Unregisterations = append(params.Unregisterations, &lsproto.Unregistration{Id: r.Id, Method: text.Method})
		}
	}
	return s.sendNow(lsproto.ClientUnregisterCapabilityInfo.NewRequestMessage(s.nextID(), params).Message())
}

func (s *Server) nextID() *jsonrpc.ID {
	return jsonrpc.NewIDString("ts" + strconv.Itoa(int(s.clientSeq.Add(1))))
}

//overlay:was sendNow
func (s *Server) send(msg *lsproto.Message) error {
	if !HasFront() || msg.Kind == jsonrpc.MessageKindResponse {
		return s.sendNow(msg)
	}
	self.mu.Lock()
	defer self.mu.Unlock()
	req := msg.AsRequest()
	waiting := self.waiting.Load()
	switch params := req.Params.(type) {
	case *lsproto.RegistrationParams:
		if self.retired.Load() {
			return errors.New("another server has taken over")
		}
		for _, r := range params.Registrations {
			r.Id = ownID(r.Id)
		}
		self.registered = append(self.registered, params.Registrations...)
		picture.told = true
		if waiting {
			s.accept(req.ID)
			return nil
		}
	case *lsproto.UnregistrationParams:
		if self.retired.Load() {
			return errors.New("another server has taken over")
		}
		for _, u := range params.Unregisterations {
			u.Id = ownID(u.Id)
			self.registered = slices.DeleteFunc(self.registered, func(r *lsproto.Registration) bool { return r.Id == u.Id })
		}
		picture.told = true
		if waiting {
			s.accept(req.ID)
			return nil
		}
	case *lsproto.WorkDoneProgressCreateParams:
		params.Token = ownToken(params.Token)
		if waiting || self.retired.Load() {
			self.hidden = *params.Token.String
			return nil
		}
	case *lsproto.ProgressParams:
		params.Token = ownToken(params.Token)
		if *params.Token.String == self.hidden || self.retired.Load() {
			return nil
		}
		self.shown = *params.Token.String
		if params.Value.End != nil {
			self.shown = ""
		}
	case *lsproto.PublishDiagnosticsParams:
		if waiting {
			return nil // The other server has said the same.
		}
	}
	return s.sendNow(msg)
}

// accept answers a request to the editor, which doesn't get it.
func (s *Server) accept(id *jsonrpc.ID) {
	s.pendingServerRequestsMu.Lock()
	defer s.pendingServerRequestsMu.Unlock()
	if answer, ok := s.pendingServerRequests[*id]; ok {
		answer <- &lsproto.ResponseMessage{ID: id, Result: json.Value("null")}
		close(answer)
		delete(s.pendingServerRequests, *id)
	}
}

// ownID keeps what two servers register apart, and their progress.
func ownID(id string) string {
	if self.number > 0 {
		id += "#" + strconv.Itoa(self.number)
	}
	return id
}

func ownToken(token lsproto.IntegerOrString) lsproto.IntegerOrString {
	id := ownID(*token.String)
	if picture.copies > 0 {
		id += "." + strconv.Itoa(picture.copies)
	}
	return lsproto.IntegerOrString{String: &id}
}

// hasClients reports whether other programs use the API of this server. They are connected to this process.
func (s *Server) hasClients() bool {
	s.apiSessionsMu.Lock()
	defer s.apiSessionsMu.Unlock()
	return len(s.apiSessions) > 0
}

// checkSize asks the front for another server if this one is too large. The first answer to a request shows how much the
// project needs.
func (s *Server) checkSize(answered bool) {
	busy, more := s.hasClients(), picture.possible && s.knowsMore()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	self.mu.Lock()
	defer self.mu.Unlock()
	if self.limit == 0 && !answered {
		return
	}
	if self.limit == 0 {
		self.limit = max(leastLimit, 2*m.HeapInuse)
		if n, err := strconv.ParseUint(os.Getenv(limitName), 10, 64); err == nil {
			self.limit = n
		}
	}
	if busy || self.waiting.Load() || self.retired.Load() || s.wantPause(m.HeapInuse, more) || m.HeapInuse <= self.limit {
		return
	}
	if self.edits < leastEdits {
		self.limit = 2 * m.HeapInuse
		return
	}
	self.limit = m.HeapInuse / 4 * 5 // To ask again if nothing comes of it.
	_ = s.sendNow((&lsproto.RequestMessage{Method: front.MethodLarge}).Message())
}
