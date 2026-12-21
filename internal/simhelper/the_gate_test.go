package simhelper

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// ── THE GATE, WITHOUT AN IPHONE ──────────────────────────────────────────────────────────────────────────────────────
//
// On a simulator the helper's port is this Mac's. On an iPhone it would be the whole network's, wherever its owner goes. So the source that is
// built is read here for every way to listen, and for the key; and the live test (live_phone_test.go) tries the doors of a real one.

const webServer = "WebDriverAgentLib/Routing/FBWebServer.m"

// gateOf reads a source of the helper and says what could open it: nothing, for the one the agent carries.
func gateOf(t *testing.T, source fs.FS) (open []string) {
	t.Helper()
	var code strings.Builder // all of it but the socket library, which listens only when it is told to
	files := map[string]string{}
	if err := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.Contains(".m.h.c.mm.swift.pch", path.Ext(name)) || path.Ext(name) == "" {
			return err
		}
		data, err := fs.ReadFile(source, name)
		files[name] = strings.ReplaceAll(string(data), "\r\n", "\n")
		if !strings.Contains(name, "/CocoaAsyncSocket/") {
			code.WriteString(files[name])
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exactly := func(times int, what, why string) {
		if got := len(regexp.MustCompile(what).FindAllString(code.String(), -1)); got != times {
			open = append(open, why)
		}
	}
	// Two things in it can listen: the server, which is given one address, and the picture stream, which nobody starts.
	exactly(2, `\bacceptOn\w+:`, "something else listens")
	exactly(1, `\bacceptOnInterface:interface port:`, "the server listens on another address than it is given")
	exactly(0, `\b(?:bind|listen)\s*\(|CFSocketCreate|nw_listener|NSNetService|NWListener|GCDAsyncUdpSocket\s+alloc|GCDAsyncUdpSocket\s+new`, "something listens by itself")
	exactly(1, `\binitScreenshotsBroadcaster\b`, "the picture stream is started") // where it is written, and never called
	exactly(1, `\[FBTCPSocket\s+(?:alloc|new)`, "another socket is opened")
	exactly(1, `HTTPServer\s+(?:alloc|new)`, "another server is started")
	server := files[webServer]
	exactly(1, `\[self\.server setInterface:bindingIP\];`, "the server is given no address")
	if len(regexp.MustCompile(`\bbindingIP\s*=[^=]`).FindAllString(server, -1)) != 1 || !strings.Contains(server, "\n"+`  NSString *bindingIP = @"127.0.0.1";`) {
		open = append(open, "the server listens on another address than 127.0.0.1")
	}
	// Every request passes the one check, before any route is looked for. A start without a sum leaves nothing that a key could match.
	exactly(1, `setConnectionClass:\[FBHTTPConnection self\]`, "a request can pass the key by")
	exactly(1, `setConnectionClass:\[`, "a request can pass the key by")
	const check = `  if (key.length == 0 || ![given isEqualToString:NSProcessInfo.processInfo.environment[@"NTH_AGENT_KEY_SHA256"] ?: @""]) {
    return nil;
  }
  return [super httpResponseForMethod:method URI:path];
}`
	if !strings.Contains(server, check) || strings.Count(server, "[super httpResponseForMethod:") != 1 ||
		!strings.Contains(server, `[[request headerField:@"`+keyHeader+`"] dataUsingEncoding:NSUTF8StringEncoding]`) {
		open = append(open, "a request without the key is answered")
	}
	return open
}

// changed is the source with one thing in one file changed.
type changed struct {
	fs.FS
	file string
	data []byte
}

func (c changed) Open(name string) (fs.File, error) {
	if name == c.file {
		return fstest.MapFS{name: {Data: c.data, Mode: 0o600}}.Open(name)
	}
	return c.FS.Open(name)
}

func change(t *testing.T, source fs.FS, file, from, to string) fs.FS {
	t.Helper()
	data, err := fs.ReadFile(source, file)
	if err != nil || strings.Count(string(data), from) != 1 {
		t.Fatalf("instrument guard: %s does not say %q once (%v)", file, from, err)
	}
	return changed{source, file, []byte(strings.Replace(string(data), from, to, 1))}
}

// listeningEverywhere is the control: a helper that would answer the whole network, and still wants the key. It exists in tests alone.
func listeningEverywhere(t *testing.T, source fs.FS) fs.FS {
	return change(t, source, webServer, `*bindingIP = @"127.0.0.1";`, `*bindingIP = nil;`)
}

func TestTheHelperListensToOneAddressAndToTheKey(t *testing.T) {
	source := os.DirFS("WebDriverAgent")
	if open := gateOf(t, source); len(open) != 0 {
		t.Fatalf("the helper is open: %s", strings.Join(open, "; "))
	}
	// And the reader finds each way it could be.
	for name, one := range map[string]fs.FS{
		"it listens everywhere":           listeningEverywhere(t, source),
		"it listens where USE_IP says":    change(t, source, webServer, `*bindingIP = @"127.0.0.1";`, `*bindingIP = FBConfiguration.bindingIPAddress;`),
		"the address is set and not used": change(t, source, webServer, `[self.server setInterface:bindingIP];`, `;`),
		"the server ignores its address":  change(t, source, "WebDriverAgentLib/Vendor/CocoaHTTPServer/HTTPServer.m", `acceptOnInterface:interface port:port`, `acceptOnInterface:nil port:port`),
		"the picture stream is started":   change(t, source, webServer, `  [self startHTTPServer];`, "  [self startHTTPServer];\n  [self initScreenshotsBroadcaster];"),
		"no sum lets everybody in":        change(t, source, webServer, `if (key.length == 0 || !`, `if (!`),
		"no check":                        change(t, source, webServer, "    return nil;\n  }\n  return [super httpResponse", "  }\n  return [super httpResponse"),
		"another connection class":        change(t, source, webServer, `setConnectionClass:[FBHTTPConnection self]`, `setConnectionClass:[RoutingConnection self]`),
	} {
		if len(gateOf(t, one)) == 0 {
			t.Errorf("%s, and the reader finds nothing", name)
		}
	}
}
