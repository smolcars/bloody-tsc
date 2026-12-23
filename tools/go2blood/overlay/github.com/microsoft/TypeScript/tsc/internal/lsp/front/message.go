package front

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"io"
	"slices"
	"strconv"
)

// reader reads messages into the same piece of memory.
type reader struct {
	r       *bufio.Reader
	message []byte // With its header, as it came. After the end, what came of the next one.
	start   int    // Of the body
}

func newReader(in io.Reader) *reader { return &reader{r: bufio.NewReaderSize(in, 1<<16)} }

func (r *reader) body() []byte { return r.message[r.start:] }

// next reads a message. It returns false at the end, or if what comes is not a message: where jsonrpc.Reader, with which a
// server reads, has an error.
func (r *reader) next() bool {
	r.message = r.message[:0]
	length := 0
	for {
		start := len(r.message)
		for more := true; more; {
			part, err := r.r.ReadSlice('\n')
			r.message = append(r.message, part...)
			more = err == bufio.ErrBufferFull
			if err != nil && !more {
				return false
			}
		}
		line := r.message[start:]
		if string(line) == "\r\n" {
			break
		}
		name, value, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			return false
		}
		if string(name) == "Content-Length" {
			var err error
			if length, err = strconv.Atoi(string(bytes.TrimSpace(value))); err != nil || length < 0 {
				return false
			}
		}
	}
	if length == 0 {
		return false
	}
	r.start = len(r.message)
	r.message = slices.Grow(r.message, length)[:r.start+length]
	n, err := io.ReadFull(r.r, r.message[r.start:])
	r.message = r.message[:r.start+n]
	return err == nil
}

// message has pieces of the text of a JSON-RPC message. What is missing is nil.
type message struct {
	id     []byte
	method []byte // Without its quotes
	params []byte
	err    []byte
}

// parse finds the parts of a message. It doesn't check that the rest is correct: whoever gets the message does.
func parse(b []byte) message {
	var m message
	members(b, func(key []byte) (*[]byte, bool) {
		switch string(key) {
		case `"id"`:
			return &m.id, true
		case `"method"`:
			return &m.method, true
		case `"params"`:
			return &m.params, true
		case `"error"`:
			return &m.err, true
		case `"result"`:
			return nil, m.id == nil // It can be long, and nobody looks at it.
		}
		return nil, true
	})
	m.method = bytes.Trim(plain(m.method), `"`)
	return m
}

// plain gives a string the usual spelling if it has escapes. Some programs write "\/".
func plain(quoted []byte) []byte {
	if bytes.IndexByte(quoted, '\\') >= 0 {
		if text, err := jsontext.AppendUnquote(nil, quoted); err == nil {
			if again, err := jsontext.AppendQuote(nil, text); err == nil {
				return again
			}
		}
	}
	return quoted
}

// hasSettings reports whether the parameters of workspace/didChangeConfiguration have some: a server takes nothing but an
// object. Editors that let it ask for them send null.
func hasSettings(params []byte) bool {
	var value []byte
	members(params, func(key []byte) (*[]byte, bool) {
		if string(key) == `"settings"` {
			return &value, true
		}
		return nil, true
	})
	return len(value) > 0 && value[0] == '{'
}

// members goes through an object and asks for each key, which has its quotes and the usual spelling, where to put its value, if anywhere,
// and whether to go on.
func members(b []byte, want func(key []byte) (*[]byte, bool)) {
	i := skipSpace(b, 0)
	if i == len(b) || b[i] != '{' {
		return
	}
	for i++; ; {
		i = skipSpace(b, i)
		if i < len(b) && b[i] == ',' {
			i = skipSpace(b, i+1)
		}
		if i >= len(b) || b[i] != '"' {
			return
		}
		end := skipValue(b, i)
		key := b[i:end]
		i = skipSpace(b, end)
		if i >= len(b) || b[i] != ':' {
			return
		}
		to, more := want(plain(key))
		if !more {
			return
		}
		i = skipSpace(b, i+1)
		end = skipValue(b, i)
		if to != nil {
			*to = b[i:end]
		}
		i = end
	}
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') {
		i++
	}
	return i
}

// skipValue returns where the value ends that starts at i.
func skipValue(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			i = skipString(b, i)
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i // After a number or a word
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		case ',', ' ', '\n', '\r', '\t':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}

func skipString(b []byte, i int) int {
	for i++; i < len(b); {
		n := bytes.IndexByte(b[i:], '"')
		if n < 0 {
			break
		}
		i += n + 1
		escapes := 0
		for b[i-2-escapes] == '\\' {
			escapes++
		}
		if escapes%2 == 0 {
			return i
		}
	}
	return len(b)
}
