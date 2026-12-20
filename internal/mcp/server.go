// Package mcp is the part of the Model Context Protocol `nth-agent mcp` needs: tools, over standard input and output. It knows
// nothing of phones.
//
// WHY NOT A LIBRARY. The official Go SDK (v1.9.1, 2026-12) would bring eight modules more into a program that goes on other
// people's computers, OAuth and URI templates among them, for transports and features this server does not have. What is
// needed is one JSON object a line, five methods and two notifications.
//
// TWO ERAS OF THE PROTOCOL ARE SPOKEN, because AI tools are moving from one to the other:
//   - revision 2026-07-28, the current one, has no handshake: every request says its version in _meta, and server/discover
//     says what this server is (modelcontextprotocol.io/specification/2026-07-28/basic/versioning);
//   - revisions 2025-11-25 back to 2024-11-05 begin with initialize.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
)

// Current is the revision this server implements; Handshakes are the earlier ones it still speaks, the newest first.
const Current = "2026-07-28"

// Handshakes are the revisions that begin with initialize.
var Handshakes = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// maxMessage is the longest line read: a hundred times the longest a tool here is called with.
const maxMessage = 4 << 20

// Content is one part of an answer: text, or a picture.
type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     []byte `json:"data,omitempty"` // base64 on the wire
	MimeType string `json:"mimeType,omitempty"`
}

// Answer is what a tool says. Failed is a call that did not do what was asked: the words say why and what to do.
type Answer struct {
	Content []Content
	Failed  bool
}

// Text is an answer of words alone.
func Text(words string) Answer { return Answer{Content: []Content{{Type: "text", Text: words}}} }

// Tool is one thing an AI tool may ask for.
type Tool struct {
	Name, Title, Description string
	// Input is the JSON Schema of its arguments.
	Input json.RawMessage
	// Looks is a tool that touches nothing; Destroys is one whose work cannot be undone. An AI tool may ask its person first
	// by these.
	Looks, Destroys bool
	// Reaches is a tool that sends something off this computer.
	Reaches bool
	Call    func(ctx context.Context, args map[string]any) Answer
}

// Caller is the AI tool on the other end, as it names itself.
type Caller struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Protocol string `json:"-"`
}

// Server answers one AI tool over one pair of streams.
type Server struct {
	Name, Title, Version, Instructions string
	Tools                              []Tool
	// Heard is told who is calling, whenever a message says so.
	Heard func(Caller)

	write   sync.Mutex
	out     io.Writer
	running sync.Mutex
	stops   map[string]context.CancelFunc
	begun   bool // an initialize was answered
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type params struct {
	Meta struct {
		Version string           `json:"io.modelcontextprotocol/protocolVersion"`
		Client  *Caller          `json:"io.modelcontextprotocol/clientInfo"`
		Can     *json.RawMessage `json:"io.modelcontextprotocol/clientCapabilities"`
	} `json:"_meta"`
	ProtocolVersion string          `json:"protocolVersion"`
	ClientInfo      *Caller         `json:"clientInfo"`
	Name            string          `json:"name"`
	Arguments       map[string]any  `json:"arguments"`
	RequestID       json.RawMessage `json:"requestId"`
}

// The codes JSON-RPC and MCP give their errors.
const (
	parseError         = -32700
	invalidRequest     = -32600
	methodNotFound     = -32601
	invalidParams      = -32602
	unsupportedVersion = -32022
)

// Serve answers until in ends or ctx does. A tool call is made one at a time, in the order they came: two taps sent together
// are two taps in that order. Everything else is answered at once. When in ends the AI tool has gone, and what it had asked
// for is stopped.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s.out, s.stops = out, map[string]context.CancelFunc{}

	calls := make(chan func(), 1024)
	var working sync.WaitGroup
	working.Add(1)
	go func() {
		defer working.Done()
		for call := range calls {
			call()
		}
	}()
	defer func() { stop(); close(calls); working.Wait() }()

	lines := make(chan []byte)
	ended := make(chan error, 1)
	go func() {
		r := bufio.NewReaderSize(in, 64<<10)
		for {
			line, err := readLine(r)
			if len(bytes.TrimSpace(line)) > 0 {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				ended <- err
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line := <-lines:
			s.hear(ctx, line, calls)
		case err := <-ended:
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, more, err := r.ReadLine()
		line = append(line, part...)
		if len(line) > maxMessage {
			return nil, fmt.Errorf("a message longer than %d MiB", maxMessage>>20)
		}
		if err != nil || !more {
			return line, err
		}
	}
}

func (s *Server) hear(ctx context.Context, line []byte, calls chan<- func()) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("[")) {
			s.fail(nil, invalidRequest, "this server takes one message a line, not a batch", nil)
			return
		}
		s.fail(nil, parseError, "that line is not JSON", nil)
		return
	}
	asks := len(m.ID) > 0 && string(m.ID) != "null"
	var p params
	if len(m.Params) > 0 {
		if err := json.Unmarshal(m.Params, &p); err != nil {
			if asks {
				s.fail(m.ID, invalidParams, "the params of "+m.Method+" could not be read", nil)
			}
			return
		}
	}
	if !asks {
		if m.Method == "notifications/cancelled" {
			s.cancel(p.RequestID)
		}
		return
	}
	if m.JSONRPC != "2.0" || m.Method == "" {
		s.fail(m.ID, invalidRequest, "that is not a JSON-RPC 2.0 request", nil)
		return
	}

	modern := p.Meta.Version != ""
	switch {
	case modern && p.Meta.Version != Current:
		s.fail(m.ID, unsupportedVersion, "Unsupported protocol version", map[string]any{"supported": []string{Current}, "requested": p.Meta.Version})
		return
	case modern && p.Meta.Can == nil:
		s.fail(m.ID, invalidParams, "_meta needs io.modelcontextprotocol/clientCapabilities", nil)
		return
	case !modern && !s.begun && m.Method != "initialize" && m.Method != "ping":
		s.fail(m.ID, invalidParams, "start with initialize, or give each request io.modelcontextprotocol/protocolVersion in _meta ("+Current+")", nil)
		return
	}
	if modern && p.Meta.Client != nil {
		s.heard(*p.Meta.Client, Current)
	}

	switch m.Method {
	case "initialize":
		version := p.ProtocolVersion
		if !slices.Contains(Handshakes, version) {
			version = Handshakes[0]
		}
		s.begun = true
		if p.ClientInfo != nil {
			s.heard(*p.ClientInfo, version)
		}
		s.reply(m.ID, false, map[string]any{"protocolVersion": version, "capabilities": capabilities, "serverInfo": s.identity(), "instructions": s.Instructions})
	case "ping":
		s.reply(m.ID, modern, map[string]any{})
	case "server/discover":
		s.reply(m.ID, modern, map[string]any{"supportedVersions": []string{Current}, "capabilities": capabilities, "instructions": s.Instructions,
			"ttlMs": 0, "cacheScope": "private"})
	case "tools/list":
		list := map[string]any{"tools": s.list()}
		if modern {
			list["ttlMs"], list["cacheScope"] = 0, "private"
		}
		s.reply(m.ID, modern, list)
	case "tools/call":
		at := slices.IndexFunc(s.Tools, func(t Tool) bool { return t.Name == p.Name })
		if at < 0 {
			s.fail(m.ID, invalidParams, fmt.Sprintf("there is no tool named %q here", p.Name), nil)
			return
		}
		s.call(ctx, s.Tools[at], m.ID, p.Arguments, modern, calls)
	default:
		s.fail(m.ID, methodNotFound, "this server does not answer "+m.Method, nil)
	}
}

var capabilities = map[string]any{"tools": map[string]any{}}

func (s *Server) heard(who Caller, protocol string) {
	if s.Heard != nil {
		who.Protocol = protocol
		s.Heard(who)
	}
}

func (s *Server) identity() map[string]any {
	return map[string]any{"name": s.Name, "title": s.Title, "version": s.Version}
}

func (s *Server) list() []map[string]any {
	list := make([]map[string]any, 0, len(s.Tools))
	for _, t := range s.Tools {
		list = append(list, map[string]any{"name": t.Name, "title": t.Title, "description": t.Description, "inputSchema": t.Input,
			"annotations": map[string]any{"readOnlyHint": t.Looks, "destructiveHint": t.Destroys, "openWorldHint": t.Reaches}})
	}
	return list
}

func (s *Server) call(ctx context.Context, t Tool, id json.RawMessage, args map[string]any, modern bool, calls chan<- func()) {
	ctx, stop := context.WithCancel(ctx)
	key := string(id)
	s.running.Lock()
	s.stops[key] = stop
	s.running.Unlock()
	if args == nil {
		args = map[string]any{}
	}
	work := func() {
		defer func() {
			s.running.Lock()
			delete(s.stops, key)
			s.running.Unlock()
			stop()
		}()
		if ctx.Err() != nil {
			return // taken back before its turn came
		}
		a := s.safely(ctx, t, args)
		if ctx.Err() != nil {
			return // nothing more is said of a call that was taken back
		}
		if a.Content == nil {
			a.Content = []Content{}
		}
		s.reply(id, modern, map[string]any{"content": a.Content, "isError": a.Failed})
	}
	select {
	case calls <- work:
	default:
		stop()
		s.fail(id, invalidRequest, "too many calls are waiting; send the next one when some have been answered", nil)
	}
}

// safely is a call whose own fault ends that call, not the server.
func (s *Server) safely(ctx context.Context, t Tool, args map[string]any) (a Answer) {
	defer func() {
		if r := recover(); r != nil {
			a = Text(fmt.Sprintf("%s failed inside the agent. Try it once more; if it fails again, please report it.", t.Name))
			a.Failed = true
		}
	}()
	return t.Call(ctx, args)
}

func (s *Server) cancel(id json.RawMessage) {
	s.running.Lock()
	defer s.running.Unlock()
	if stop := s.stops[string(id)]; stop != nil {
		stop()
	}
}

func (s *Server) reply(id json.RawMessage, modern bool, result map[string]any) {
	if modern {
		result["resultType"] = "complete"
		result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": s.identity()}
	}
	s.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *Server) fail(id json.RawMessage, code int, words string, data any) {
	problem := map[string]any{"code": code, "message": words}
	if data != nil {
		problem["data"] = data
	}
	m := map[string]any{"jsonrpc": "2.0", "error": problem}
	if len(id) > 0 {
		m["id"] = id
	}
	s.send(m)
}

// send writes one message on one line. JSON keeps a line break inside a string as \n, so a message never spans two.
func (s *Server) send(m map[string]any) {
	var line bytes.Buffer
	e := json.NewEncoder(&line)
	e.SetEscapeHTML(false)
	if e.Encode(m) != nil {
		return
	}
	s.write.Lock()
	defer s.write.Unlock()
	_, _ = s.out.Write(line.Bytes())
}
