package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// line is one AI tool's end of a server.
type line struct {
	t    *testing.T
	in   io.WriteCloser
	out  *bufio.Scanner
	done chan error
}

func open(t *testing.T, s *Server) *line {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	l := &line{t: t, in: inW, out: bufio.NewScanner(outR), done: make(chan error, 1)}
	go func() { l.done <- s.Serve(context.Background(), inR, outW); _ = outW.Close() }()
	t.Cleanup(func() { _ = inW.Close(); go io.Copy(io.Discard, outR) })
	return l
}

func (l *line) send(message string) {
	l.t.Helper()
	if _, err := io.WriteString(l.in, message+"\n"); err != nil {
		l.t.Fatal(err)
	}
}

func (l *line) hear() map[string]any {
	l.t.Helper()
	if !l.out.Scan() {
		l.t.Fatal("the server said nothing more")
	}
	var m map[string]any
	if err := json.Unmarshal(l.out.Bytes(), &m); err != nil || m["jsonrpc"] != "2.0" {
		l.t.Fatalf("not a message: %s", l.out.Bytes())
	}
	return m
}

func (l *line) ask(message string) map[string]any { l.t.Helper(); l.send(message); return l.hear() }

func dig(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		in, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = in[p]
	}
	return v
}

func testServer() *Server {
	return &Server{Name: "nthcase-phone", Version: "1", Instructions: "Do it.", Tools: []Tool{
		{Name: "echo", Description: "Say it back.", Input: json.RawMessage(`{"type":"object"}`), Looks: true,
			Call: func(_ context.Context, args map[string]any) Answer { s, _ := args["say"].(string); return Text(s) }},
		{Name: "wait", Input: json.RawMessage(`{"type":"object"}`),
			Call: func(ctx context.Context, _ map[string]any) Answer { <-ctx.Done(); return Text("stopped") }},
		{Name: "fall", Input: json.RawMessage(`{"type":"object"}`), Call: func(context.Context, map[string]any) Answer { panic("x") }},
	}}
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"tester","version":"2"}}`

func TestTheCurrentRevisionNeedsNoHandshake(t *testing.T) {
	s := testServer()
	heard := make(chan Caller, 9)
	s.Heard = func(c Caller) { heard <- c }
	l := open(t, s)
	m := l.ask(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{` + meta + `}}`)
	if dig(m, "result", "resultType") != "complete" || dig(m, "result", "supportedVersions").([]any)[0] != Current || dig(m, "result", "instructions") != "Do it." {
		t.Fatalf("%v", m)
	}
	if who := <-heard; who != (Caller{"tester", "2", Current}) {
		t.Fatalf("%+v", who)
	}
	m = l.ask(`{"jsonrpc":"2.0","id":"two","method":"tools/list","params":{` + meta + `}}`)
	if m["id"] != "two" || len(dig(m, "result", "tools").([]any)) != 3 || dig(m, "result", "cacheScope") != "private" {
		t.Fatalf("%v", m)
	}
	m = l.ask(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"say":"one\ntwo"},` + meta + `}}`)
	if dig(m, "result", "content").([]any)[0].(map[string]any)["text"] != "one\ntwo" || dig(m, "result", "isError") != false {
		t.Fatalf("%v", m)
	}
}

func TestTheEarlierRevisionsBeginWithInitialize(t *testing.T) {
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2024-11-05": "2024-11-05", "1999-01-01": "2025-11-25", Current: "2025-11-25"} {
		l := open(t, testServer())
		m := l.ask(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"` + asked + `","capabilities":{},"clientInfo":{"name":"old","version":"1"}}}`)
		if dig(m, "result", "protocolVersion") != want || dig(m, "result", "serverInfo", "name") != "nthcase-phone" {
			t.Fatalf("%s: %v", asked, m)
		}
		l.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		m = l.ask(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		if dig(m, "result", "tools") == nil || dig(m, "result", "resultType") != nil {
			t.Fatalf("%v", m)
		}
	}
}

func TestAMistakeIsAnsweredWithItsCode(t *testing.T) {
	l := open(t, testServer())
	for _, c := range []struct {
		message string
		code    float64
	}{
		{`nonsense`, parseError},
		{`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, invalidRequest},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, invalidParams},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2030-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`, unsupportedVersion},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`, invalidParams},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"install",` + meta + `}}`, invalidParams},
		{`{"jsonrpc":"2.0","id":1,"method":"prompts/list","params":{` + meta + `}}`, methodNotFound},
	} {
		if m := l.ask(c.message); dig(m, "error", "code") != c.code {
			t.Fatalf("%s: %v", c.message, m)
		}
	}
	m := l.ask(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"fall",` + meta + `}}`)
	if dig(m, "result", "isError") != true {
		t.Fatalf("a tool that fails inside ends its call and not the server: %v", m)
	}
}

func TestACallTakenBackIsStoppedAndNeverAnswered(t *testing.T) {
	l := open(t, testServer())
	l.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait",` + meta + `}}`)
	// While it runs, everything else is answered.
	if m := l.ask(`{"jsonrpc":"2.0","id":2,"method":"server/discover","params":{` + meta + `}}`); m["id"] != 2.0 {
		t.Fatalf("%v", m)
	}
	l.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	if m := l.ask(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"say":"x"},` + meta + `}}`); m["id"] != 3.0 {
		t.Fatalf("the call taken back was answered: %v", m)
	}
}

func TestTheServerEndsWhenTheAIToolGoes(t *testing.T) {
	l := open(t, testServer())
	l.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait",` + meta + `}}`)
	_ = l.in.Close()
	select {
	case err := <-l.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it is still running")
	}
}

func TestCallsAreMadeInTheOrderTheyCame(t *testing.T) {
	l := open(t, testServer())
	go func() {
		for _, n := range "abcdefghij" {
			_, _ = io.WriteString(l.in, `{"jsonrpc":"2.0","id":"`+string(n)+`","method":"tools/call","params":{"name":"echo","arguments":{"say":"x"},`+meta+"}}\n")
		}
	}()
	var order strings.Builder
	for range 10 {
		order.WriteString(l.hear()["id"].(string))
	}
	if order.String() != "abcdefghij" {
		t.Fatal(order.String())
	}
}
