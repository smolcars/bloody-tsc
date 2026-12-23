package front

import (
	"bufio"
	"io"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, test := range []struct{ body, id, method, params string }{
		{`{"jsonrpc":"2.0","id":1,"method":"a/b","params":{"x":[1,"}\\\"]"],"y":{}}}`, `1`, `a/b`, `{"x":[1,"}\\\"]"],"y":{}}`},
		{` { "params" : null , "method" : "exit" } `, ``, `exit`, `null`},
		{`{"jsonrpc":"2.0","id":"ts7","result":{"method":"no"}}`, `"ts7"`, ``, ``},
		{`{"result":{"method":"no"},"id":"a\\"}`, `"a\\"`, ``, ``},
		{`{"jsonrpc":"2.0","method":"a","params":"\\\\"}`, ``, `a`, `"\\\\"`},
		{`{"id":3}`, `3`, ``, ``},
		{`{"\u0069d":4,"m\u0065thod":"a"}`, `4`, `a`, ``},
		{`{"method":"unfinished`, ``, `unfinished`, ``},
		{`[]`, ``, ``, ``},
	} {
		m := parse([]byte(test.body))
		if string(m.id) != test.id || string(m.method) != test.method || string(m.params) != test.params {
			t.Errorf("%s: id %s, method %s, params %s", test.body, m.id, m.method, m.params)
		}
	}
}

func TestSettings(t *testing.T) {
	for params, want := range map[string]bool{
		`{"settings":null}`: false, `{ "settings" : null }`: false, `null`: false, `{}`: false, ``: false, `{"settings":}`: false,
		`{"settings":{}}`: true, `{"x":{"settings":null}, "settings": {"js/ts":{}}}`: true,
	} {
		if hasSettings([]byte(params)) != want {
			t.Errorf("%s: %v", params, !want)
		}
	}
}

func TestReader(t *testing.T) {
	first, second := "Content-Length: 2\r\nX: y\r\n\r\n{}", "X: "+strings.Repeat("y", 1<<17)+"\r\nContent-Length:4\r\n\r\nnull"
	r := reader{r: bufio.NewReader(strings.NewReader(first + second + "Content-Length: 9\r\n\r\n{}"))}
	for _, want := range []string{first, second} {
		if !r.next() || string(r.message) != want {
			t.Errorf("%q instead of %q", r.message, want)
		}
	}
	if string(r.body()) != "null" {
		t.Errorf("%q", r.body())
	}
	if r.next() || string(r.message) != "Content-Length: 9\r\n\r\n{}" {
		t.Errorf("a cut off message: %q", r.message)
	}
}

// The front must not wait for more where a server would end.
func TestReaderEnds(t *testing.T) {
	for _, text := range []string{
		"Hello\r\n", "Content-Length: many\r\n", "Content-Length: -1\r\n", "Content-Length: 2\n\n",
		"Content-Length: 0\r\n\r\n", "content-length: 2\r\n\r\n",
	} {
		r := newReader(io.MultiReader(strings.NewReader(text), waiting{t}))
		if r.next() || string(r.message) != text {
			t.Errorf("%q after %q", r.message, text)
		}
	}
}

type waiting struct{ t *testing.T }

func (w waiting) Read([]byte) (int, error) {
	w.t.Error("waits for more")
	return 0, io.EOF
}
