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

	"github.com/microsoft/TypeScript/tsc/internal/json"
	"github.com/microsoft/TypeScript/tsc/internal/jsonrpc"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/front"
	"github.com/microsoft/TypeScript/tsc/internal/lsp/lsproto"
)

// What a language server does that can be replaced by another one: see the package front.

// For tests: how many bytes are too many.
const limitName = "BLOODY_TSC_SERVER_LIMIT"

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
	registered []*lsproto.Unregistration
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
	s := newServer(opts)
	if HasFront() {
		s.clientSeq.Store(int32(self.number * front.RequestsPerServer))
		self.waiting.Store(self.number > 0)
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
		self.waiting.Store(false)
		return nil, nil
	case front.MethodRetire:
		return nil, s.retire(req)
	}
	work, err := s.handle(ctx, req)
	if req.ID == nil || err != nil || !strings.HasPrefix(string(req.Method), "textDocument/") {
		return work, err
	}
	if work == nil {
		s.checkSize()
		return nil, nil
	}
	return func() error {
		defer s.checkSize()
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

// retire takes back what this server has registered with the editor. The next one has registered its own by now.
func (s *Server) retire(req *lsproto.RequestMessage) error {
	self.retired.Store(true)
	self.mu.Lock()
	registered := self.registered
	self.mu.Unlock()
	if len(registered) > 0 {
		info := lsproto.ClientUnregisterCapabilityInfo
		if err := s.sendClientRequestFireAndForget(info, &lsproto.UnregistrationParams{Unregisterations: registered}); err != nil {
			return err
		}
	}
	return s.sendResult(req.ID, true)
}

//overlay:was sendNow
func (s *Server) send(msg *lsproto.Message) error {
	if HasFront() && msg.Kind != jsonrpc.MessageKindResponse {
		switch params := msg.AsRequest().Params.(type) {
		case *lsproto.RegistrationParams:
			if self.retired.Load() {
				return errors.New("another server has taken over")
			}
			register(params)
		case *lsproto.UnregistrationParams:
			unregister(params)
		case *lsproto.WorkDoneProgressCreateParams, *lsproto.ProgressParams:
			if self.waiting.Load() {
				return nil
			}
		}
	}
	return s.sendNow(msg)
}

// ownID keeps the registrations of two servers apart.
func ownID(id string) string {
	if self.number > 0 {
		id += "#" + strconv.Itoa(self.number)
	}
	return id
}

func register(params *lsproto.RegistrationParams) {
	self.mu.Lock()
	defer self.mu.Unlock()
	for _, r := range params.Registrations {
		r.Id = ownID(r.Id)
		var text struct {
			Method string `json:"method"`
		}
		if data, err := json.Marshal(r); err == nil && json.Unmarshal(data, &text) == nil {
			self.registered = append(self.registered, &lsproto.Unregistration{Id: r.Id, Method: text.Method})
		}
	}
}

func unregister(params *lsproto.UnregistrationParams) {
	if self.retired.Load() {
		return // From retire
	}
	self.mu.Lock()
	defer self.mu.Unlock()
	for _, u := range params.Unregisterations {
		u.Id = ownID(u.Id)
		self.registered = slices.DeleteFunc(self.registered, func(r *lsproto.Unregistration) bool { return r.Id == u.Id })
	}
}

// checkSize asks the front for another server if this one is too large.
func (s *Server) checkSize() {
	s.apiSessionsMu.Lock()
	busy := len(s.apiSessions) > 0
	s.apiSessionsMu.Unlock()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	self.mu.Lock()
	defer self.mu.Unlock()
	if self.limit == 0 {
		self.limit = max(leastLimit, 2*m.HeapInuse)
		if n, err := strconv.ParseUint(os.Getenv(limitName), 10, 64); err == nil {
			self.limit = n
		}
	}
	if m.HeapInuse <= self.limit || busy || self.waiting.Load() || self.retired.Load() {
		return
	}
	if self.edits < leastEdits {
		self.limit = 2 * m.HeapInuse
		return
	}
	self.limit = m.HeapInuse / 4 * 5 // To ask again if nothing comes of it.
	_ = s.sendNow((&lsproto.RequestMessage{Method: front.MethodLarge}).Message())
}
