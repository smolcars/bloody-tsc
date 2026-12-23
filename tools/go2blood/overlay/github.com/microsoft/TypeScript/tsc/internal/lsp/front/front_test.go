package front

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The servers of these tests are the test program itself, which knows nothing about TypeScript: it answers every request
// with its number and how many documents it knows.
func TestMain(m *testing.M) {
	number, isServer := os.LookupEnv(WorkerName)
	if !isServer {
		os.Exit(m.Run())
	}
	os.Exit(serve(number, os.Getenv("FRONT_TEST")))
}

func serve(number, how string) int {
	r := newReader(os.Stdin)
	say := func(text string) { fmt.Print(header(len(text)), text) }
	documents, clients := 0, false
	for r.next() {
		m := parse(r.body())
		method := string(m.method)
		switch {
		case method == "textDocument/didOpen":
			documents++
		case method == "test/large":
			say(`{"method":"` + MethodLarge + `"}`)
		case method == "custom/initializeAPISession":
			clients = true
		case method == MethodDocuments && (clients || how == "keep"):
			say(`{"method":"` + MethodKeep + `"}`)
		case method == MethodDocuments:
			for range documents {
				say(`{"method":"` + MethodDocument + `","params":{}}`)
			}
		case method == "exit":
			return 7
		case number != "0" && how == "crash" && strings.HasPrefix(string(m.id), `"bloody-`):
			return 3
		case method == "test/wait":
			time.Sleep(time.Second)
		case number != "0" && how == "slow":
			time.Sleep(100 * time.Millisecond)
		case number != "0" && how == "hang":
			time.Sleep(time.Minute)
		case number == "0" && how == "hang at the end" && method == MethodRetire:
			time.Sleep(time.Minute)
		case how == "refuse" && method == MethodServe:
			say(`{"id":` + string(m.id) + `,"error":{"code":-32603}}`)
			continue
		case how == "tell" && method == MethodServe:
			time.Sleep(100 * time.Millisecond)
			say(`{"method":"test/serves"}`)
		case (how == "tell" || how == "refuse") && method == MethodRetire:
			say(`{"method":"test/retires"}`)
		case method == "":
			say(`{"method":"test/answered by ` + number + `"}`)
			continue
		}
		if m.id != nil {
			say(`{"id":` + string(m.id) + `,"result":"` + number + " " + strconv.Itoa(documents) + `"}`)
		}
	}
	return 1
}

type editor struct {
	t      *testing.T
	in     io.Writer
	out    *reader
	status chan int
}

func start(t *testing.T, how string) *editor {
	t.Setenv("FRONT_TEST", how)
	fromEditor, in := io.Pipe()
	out, toEditor := io.Pipe()
	e := &editor{t, in, newReader(out), make(chan int, 1)}
	go func() {
		status, _ := Run(context.Background(), nil, fromEditor, toEditor)
		e.status <- status
	}()
	e.ask("1", "initialize", "0 0")
	e.tell("textDocument/didOpen")
	return e
}

func (e *editor) write(text string) { _, _ = io.WriteString(e.in, header(len(text))+text) }

func (e *editor) tell(method string) { e.write(`{"method":"` + method + `","params":{}}`) }

func (e *editor) ask(id, method, want string) {
	e.t.Helper()
	e.write(`{"id":` + id + `,"method":"` + method + `","params":{}}`)
	e.hear(`{"id":` + id + `,"result":"` + want + `"}`)
}

func (e *editor) hear(want string) {
	e.t.Helper()
	got := make(chan string, 1)
	go func() { e.out.next(); got <- string(e.out.body()) }()
	select {
	case text := <-got:
		if text != want {
			e.t.Fatalf("%s instead of %s", text, want)
		}
	case <-time.After(10 * time.Second):
		e.t.Fatal("nothing instead of " + want)
	}
}

// replaceUntil has the servers replaced, and checks that every one knows the document.
func (e *editor) replaceUntil(last int) {
	e.t.Helper()
	number := 0
	for start := time.Now(); number < last; {
		e.tell("test/large")
		e.write(`{"id":5,"method":"textDocument/hover","params":{}}`)
		e.out.next()
		var now, documents int
		if _, err := fmt.Sscanf(string(e.out.body()), `{"id":5,"result":"%d %d"}`, &now, &documents); err != nil || now < number || documents != 1 {
			e.t.Fatalf("%s after server %d", e.out.body(), number)
		}
		number = now
		if time.Since(start) > 10*time.Second {
			e.t.Fatalf("no server after number %d", number)
		}
	}
}

func (e *editor) exit() {
	e.t.Helper()
	e.tell("exit")
	select {
	case status := <-e.status:
		if status != 7 {
			e.t.Fatalf("exit status %d", status)
		}
	case <-time.After(10 * time.Second):
		e.t.Fatal("the front doesn't end")
	}
}

func TestReplace(t *testing.T) {
	e := start(t, "")
	e.replaceUntil(5)
	e.exit()
}

// What a server answers comes back with the editor's id, also if that looks like one of the front.
func TestIDs(t *testing.T) {
	e := start(t, "")
	e.ask(`"bloody/warm"`, "a", "0 1")
	e.ask(`"\u00e9\/"`, "a", "0 1")
	if a, b := key([]byte(`"\u00e9\/\""`)), key([]byte(`"é/\u0022"`)); a != b {
		t.Errorf("%s is not %s", a, b)
	}
	e.exit()
}

// An answer of the editor goes to the server that has asked.
func TestAnswer(t *testing.T) {
	e := start(t, "tell")
	e.tell("test/large")
	e.hear(`{"method":"test/serves"}`)
	e.hear(`{"method":"test/retires"}`)
	for _, id := range []string{`"ts1000001"`, `"\u0074s1000001"`} {
		e.write(`{"id":` + id + `,"result":null}`)
		e.hear(`{"method":"test/answered by 1"}`)
	}
	e.exit()
}

func TestSuccessorFails(t *testing.T) {
	for _, how := range []string{"crash", "hang", "keep"} {
		t.Run(how, func(t *testing.T) {
			e := start(t, how)
			for range 3 {
				e.tell("test/large")
				e.write(`{"method":"textDocument/didChange","params":"` + strings.Repeat("x", 1<<20) + `"}`)
				for range 100 {
					e.ask(`2`, "textDocument/hover", "0 1")
				}
			}
			e.exit()
		})
	}
}

// The old server takes back what it has registered when the new one has registered its own: else nobody would hear
// about a file that changes in between.
func TestOrder(t *testing.T) {
	e := start(t, "tell")
	e.tell(`test\/large`)
	e.hear(`{"method":"test/serves"}`)
	e.hear(`{"method":"test/retires"}`)
	e.exit()
}

// If the editor refuses what the new server registers, what the old one has registered must stay.
func TestRefused(t *testing.T) {
	e := start(t, "refuse")
	e.replaceUntil(3)
	e.exit()
}

func TestOldServerHangs(t *testing.T) {
	e := start(t, "hang at the end")
	e.replaceUntil(1)
	e.exit()
}

func TestAPIClientKeepsServer(t *testing.T) {
	e := start(t, "slow")
	e.tell("test/large")
	e.ask("3", "custom/initializeAPISession", "0 1")
	time.Sleep(500 * time.Millisecond)
	e.ask("4", "textDocument/hover", "0 1")
	e.exit()
}

// The server that gets `exit` has something else to do first. Meanwhile the next one would be ready.
func TestExitDuringReplacement(t *testing.T) {
	e := start(t, "slow")
	e.tell("test/large")
	time.Sleep(50 * time.Millisecond)
	e.tell("test/wait")
	e.exit()
}

func TestNotAMessage(t *testing.T) {
	for _, text := range []string{"Content-Length: many\r\n\r\n", "Hello\r\n"} {
		e := start(t, "")
		_, _ = io.WriteString(e.in, text)
		if status := <-e.status; status != 1 {
			t.Errorf("exit status %d after %q", status, text)
		}
	}
}
