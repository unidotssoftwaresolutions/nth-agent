package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// THE WHOLE PROGRAM, AS AN AI TOOL RUNS IT: the real binary on two pipes, its real adb guard, and a stand-in adb first on PATH with a phone
// behind it. ANDROID_ADB_SERVER_PORT names a port this test holds, so no adb server of this machine is asked anything.

type aiTool struct {
	t      *testing.T
	home   string
	in     io.WriteCloser
	out    *bufio.Scanner
	stderr *bytes.Buffer
	cmd    *exec.Cmd
	next   int
}

// phoneID is what an AI tool is given for the stand-in phone (internal/drive/ids.go).
const phoneID = "android-747ec4f2"

func built(t *testing.T) (agent, adbDir string) {
	t.Helper()
	dir := t.TempDir()
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	agent, adbDir = filepath.Join(dir, "nth-agent"+exe), filepath.Join(dir, "sdk")
	for out, pkg := range map[string]string{agent: ".", filepath.Join(adbDir, "adb"+exe): "../../internal/drive/fakephone/adb"} {
		if said, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
			t.Fatalf("go build %s: %v\n%s", pkg, err, said)
		}
	}
	t.Cleanup(func() { // the claim of the stand-in's serial, which the agent keeps in the machine's /tmp
		sum := sha256.Sum256([]byte(fakephone.Serial))
		_ = os.Remove("/tmp/nth-agent-phone-" + hex.EncodeToString(sum[:16]))
	})
	return agent, adbDir
}

func environment(t *testing.T, home, adbDir string) []string {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return slices.Contains([]string{"PATH", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "ANDROID_HOME", "ANDROID_SDK_ROOT",
			"ADB_SERVER_SOCKET", "ANDROID_ADB_SERVER_ADDRESS", "ANDROID_ADB_SERVER_PORT"}, strings.ToUpper(name))
	})
	return append(env, "PATH="+adbDir+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+home, "USERPROFILE="+home,
		"LOCALAPPDATA="+filepath.Join(home, "local"), "APPDATA="+filepath.Join(home, "roaming"),
		"ANDROID_ADB_SERVER_PORT="+strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
}

func startAITool(t *testing.T, agent, adbDir string, flags ...string) *aiTool {
	t.Helper()
	home := t.TempDir()
	return startAIToolIn(t, agent, home, environment(t, home, adbDir), flags...)
}

func startAIToolIn(t *testing.T, agent, home string, env []string, flags ...string) *aiTool {
	t.Helper()
	a := &aiTool{t: t, home: home, stderr: &bytes.Buffer{}}
	a.cmd = exec.Command(agent, append([]string{"mcp"}, flags...)...)
	a.cmd.Env, a.cmd.Stderr = env, a.stderr
	a.in, _ = a.cmd.StdinPipe()
	out, _ := a.cmd.StdoutPipe()
	a.out = bufio.NewScanner(out)
	a.out.Buffer(nil, 8<<20)
	if err := a.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.cmd.Process.Kill() })
	return a
}

func (a *aiTool) ask(method string, params map[string]any) map[string]any {
	a.t.Helper()
	a.next++
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": a.next, "method": method, "params": params})
	if _, err := a.in.Write(append(line, '\n')); err != nil {
		a.t.Fatal(err)
	}
	if !a.out.Scan() {
		a.t.Fatalf("no answer to %s; stderr: %s", method, a.stderr)
	}
	var m struct {
		ID     int            `json:"id"`
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	if err := json.Unmarshal(a.out.Bytes(), &m); err != nil || m.ID != a.next {
		a.t.Fatalf("%s was answered with %s", method, a.out.Bytes())
	}
	if m.Error != nil {
		return m.Error
	}
	return m.Result
}

func (a *aiTool) begin() {
	a.ask("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "Tester\x1b[31m", "version": "1"}})
	_, _ = io.WriteString(a.in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
}

func (a *aiTool) call(tool string, args map[string]any) (said string, failed bool) {
	a.t.Helper()
	r := a.ask("tools/call", map[string]any{"name": tool, "arguments": args})
	content, _ := r["content"].([]any)
	for _, c := range content {
		if text, ok := c.(map[string]any)["text"].(string); ok {
			said += text
		}
	}
	failed, _ = r["isError"].(bool)
	return said, failed
}

func (a *aiTool) leaves() {
	a.t.Helper()
	_ = a.in.Close()
	done := make(chan error, 1)
	go func() { done <- a.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			a.t.Fatalf("it ended with %v: %s", err, a.stderr)
		}
	case <-time.After(2 * time.Minute): // it lets go of the phone in seconds, and no computer is so slow: this only ends a test that hangs
		a.t.Fatal("it still runs after the AI tool went")
	}
}

func (a *aiTool) person(agent, adbDir string, args ...string) string {
	a.t.Helper()
	cmd := exec.Command(agent, args...)
	cmd.Env = environment(a.t, a.home, adbDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		a.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestAnAIToolDrivesThePhoneThroughTheRealProgram(t *testing.T) {
	agent, adbDir := built(t)
	a := startAITool(t, agent, adbDir)
	a.begin()
	if said, failed := a.call("devices", nil); failed || !strings.Contains(said, phoneID+": Pixel 8, Android 16, 1080x2400, ready") {
		t.Fatalf("devices: %s", said)
	}
	list, _ := a.call("elements", nil)
	id := ""
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, "password field") {
			id, _, _ = strings.Cut(line, " ")
		}
	}
	if said, failed := a.call("type", map[string]any{"id": id, "text": "correct horse", "secret": true, "enter": true}); failed || !strings.Contains(said, "The screen changed.") {
		t.Fatalf("type: %s", said)
	}
	if said, failed := a.call("elements", nil); failed || !strings.Contains(said, `"Lobby"`) { // read ahead, after the answer above
		t.Fatalf("elements: %s", said)
	}
	if said, failed := a.call("tap", map[string]any{"id": id}); !failed || !strings.Contains(said, "Call elements again.") {
		t.Fatalf("an old id: %s", said)
	}
	if said, failed := a.call("press", map[string]any{"device": "R5CT99ZZZZZ", "key": "back"}); !failed || !strings.Contains(said, "is not a phone offered here") {
		t.Fatalf("a phone that is not here: %s", said)
	}
	a.leaves()

	shown := a.person(agent, adbDir, "mcp", "log")
	for _, want := range []string{"Tester", "Typed a secret into", "Call elements again.", "Kept on this computer only: "} {
		if !strings.Contains(shown, want) {
			t.Fatalf("mcp log does not say %q:\n%s", want, shown)
		}
	}
	whole := a.person(agent, adbDir, "mcp", "log", "--json")
	var read sessionlog.Read
	if err := json.Unmarshal([]byte(whole), &read); err != nil || len(read.Entries) != 4 {
		t.Fatalf("%v:\n%s", err, whole)
	}
	if strings.Contains(whole+shown+a.stderr.String(), "correct horse") || strings.Contains(shown, "\x1b") {
		t.Fatal("the secret, or an escape code of the AI tool's name, is in the log")
	}
}

// STEP 2 IS STEP 2 EVERYWHERE: in what test_steps says, in what a person reads in `mcp log`, and in --json.
func TestAStepHasOneNumberEverywhere(t *testing.T) {
	agent, adbDir := built(t)
	a := startAITool(t, agent, adbDir)
	a.begin()
	a.call("devices", nil) // about no phone, so it has no number
	a.call("open_app", map[string]any{"app": fakephone.Shop})
	list, _ := a.call("elements", nil)
	id := ""
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, `"Email"`) {
			id, _, _ = strings.Cut(line, " ")
		}
	}
	if said, failed := a.call("type", map[string]any{"id": id, "text": "ada"}); failed {
		t.Fatalf("type: %s", said)
	}
	const want = "A test of com.example.shop, 1 step:\n 3  Type ada into the Email field\nIt checks nothing yet. Give save_test a text the screen should show."
	for range 2 { // asked twice, the same: asking is no step
		if said, failed := a.call("test_steps", nil); failed || said != want {
			t.Fatalf("test_steps: %s", said)
		}
	}
	a.leaves()

	shown := a.person(agent, adbDir, "mcp", "log")
	if !regexp.MustCompile(`(?m)^ *3  \d\d:\d\d:\d\d  type  .*Typed "ada"`).MatchString(shown) || strings.Contains(shown, "test_steps") {
		t.Fatalf("mcp log has another step 3:\n%s", shown)
	}
	var read sessionlog.Read
	if err := json.Unmarshal([]byte(a.person(agent, adbDir, "mcp", "log", "--json")), &read); err != nil || len(read.Entries) != 3 {
		t.Fatalf("%v: %+v", err, read)
	}
	for i, e := range read.Entries {
		if e.Number != i+1 || (e.Number == 3) != (e.Tool == "type") {
			t.Errorf("--json: %s is %d, in place %d", e.Tool, e.Number, i+1)
		}
	}
}

func TestTheLimitsTypedAfterMcpHoldInTheRealProgram(t *testing.T) {
	agent, adbDir := built(t)
	list := func(flags ...string) (names []string) {
		a := startAITool(t, agent, adbDir, flags...)
		a.begin()
		for _, tool := range a.ask("tools/list", nil)["tools"].([]any) {
			names = append(names, tool.(map[string]any)["name"].(string))
		}
		a.leaves()
		return names
	}
	if got := list("--read-only"); !slices.Equal(got, []string{"devices", "elements", "screen", "apps", "logs"}) {
		t.Fatalf("--read-only: %v", got)
	}
	if got := list(); len(got) != 14 || slices.Contains(got, "install") {
		t.Fatalf("%v", got)
	}
	if got := list("--allow-app-changes"); len(got) != 17 || !slices.Contains(got, "clear_data") {
		t.Fatalf("--allow-app-changes: %v", got)
	}
	a := startAITool(t, agent, adbDir, "--device", "R5CT20FGHIJ")
	a.begin()
	if said, failed := a.call("elements", map[string]any{"device": fakephone.Serial}); !failed || !strings.Contains(said, "is not a phone offered here") {
		t.Fatalf("--device: %s", said)
	}
	a.leaves()
}

// A PERSON TYPES THE SERIAL THAT `devices` SHOWS THEM, AND THE AI TOOL IS GIVEN THE ID OF OURS. Settings written before go on to work, with either.
func TestAPersonHasTheSerialAndTheAIToolTheID(t *testing.T) {
	agent, adbDir := built(t)
	for _, name := range []string{fakephone.Serial, phoneID} {
		a := startAITool(t, agent, adbDir, "--device", name)
		a.begin()
		if said, failed := a.call("devices", nil); failed || !strings.HasPrefix(said, phoneID+": Pixel 8") {
			t.Errorf("--device %s: %s", name, said)
		}
		for _, device := range []string{fakephone.Serial, phoneID} {
			if said, failed := a.call("press", map[string]any{"device": device, "key": "home"}); failed {
				t.Errorf("--device %s, device %s: %s", name, device, said)
			}
		}
		a.leaves()
		if kept := a.stderr.String() + a.person(agent, adbDir, "mcp", "log", "--json"); strings.Contains(kept, fakephone.Serial) || !strings.Contains(kept, phoneID) {
			t.Errorf("--device %s: stderr and the record:\n%s", name, kept)
		}
		// The settings are a file the AI tool may read.
		if setup := a.person(agent, adbDir, "mcp", "setup", "--device", name); strings.Contains(setup, fakephone.Serial) || !strings.Contains(setup, "--device "+phoneID) {
			t.Errorf("mcp setup --device %s:\n%s", name, setup)
		}
	}
}

func TestAnIDForAITools(t *testing.T) {
	for name, want := range map[string]string{fakephone.Serial: phoneID, phoneID: phoneID, "emulator-5554": "emulator-5554",
		"11111111-2222-3333-4444-555555555555": "11111111-2222-3333-4444-555555555555", // a simulator
		"00008110-0000C0FFEE0000B2":            simulator.IDOf("00008110-0000C0FFEE0000B2")} {
		if got := idForAITools(name); got != want {
			t.Errorf("%s is %s, want %s", name, got, want)
		}
	}
}

// ── what a person types ──────────────────────────────────────────────────────────────────────────────────────────────

func TestAMistakeAfterMcpIsSaid(t *testing.T) {
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"mcp", "--json"}, "--json is for mcp log"},
		{[]string{"mcp", "--read-only", "--allow-app-changes"}, "opposite things"},
		{[]string{"mcp", "setup", "--device", "a b"}, "is not a phone's id"},
		{[]string{"mcp", "log", "--read-only"}, "does nothing with mcp log"},
		{[]string{"mcp", "unlink", "--read-only"}, "does nothing with mcp unlink"},
		{[]string{"mcp", "unlink", "--json"}, "--json is for mcp log"},
		{[]string{"mcp", "start"}, "it is one of: setup, log, unlink"},
	} {
		var out, errOut bytes.Buffer
		if code := run(c.args, strings.NewReader(""), &out, &errOut); code != exitMistake || !strings.Contains(errOut.String(), c.says) || out.Len() != 0 {
			t.Fatalf("%v: exit %d, stdout %q, stderr %s", c.args, code, out.String(), errOut.String())
		}
	}
}

// What the AI tool sees, where it goes, how to stop it, and what it cannot type are said where a person connects one.
func TestSetupSaysWhatTheAIToolSeesAndHowToStopIt(t *testing.T) {
	for _, system := range []string{"darwin", "linux", "windows"} {
		said := strings.Join(strings.Fields(mcpsetup.Text(system, []string{"npx", "-y", "nthcase-agent@latest", "mcp"}, nil, "", ui.Mode{})), " ")
		for _, want := range []string{"sees everything on the phone's screen", "names, messages and notifications", "sends what it reads to its own provider",
			"To stop it, close the AI tool", "after five minutes without use", "only what an English keyboard has"} {
			if !strings.Contains(said, want) {
				t.Errorf("%s: it does not say %q", system, want)
			}
		}
	}
}

func TestSetupCarriesTheLimitsToEveryAITool(t *testing.T) {
	served := []string{"npx", "-y", "nthcase-agent@latest", "mcp", "--read-only", "--device", fakephone.Serial}
	for _, system := range []string{"darwin", "linux", "windows"} {
		text := mcpsetup.Text(system, served, nil, "", ui.Mode{})
		if got := strings.Count(text, "-- npx -y nthcase-agent@latest mcp --read-only --device "+fakephone.Serial); got != 2 {
			t.Fatalf("%s: %d commands:\n%s", system, got, text)
		}
		blocks := 0
		for _, part := range strings.Split(text, "\n\n") {
			at := strings.Index(part, "\n  {")
			if at < 0 {
				continue
			}
			var file struct {
				MCPServers map[string]struct {
					Command string
					Args    []string
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(part[at:]), &file); err != nil {
				t.Fatalf("%s: a block a person copies is not JSON: %v\n%s", system, err, part)
			}
			if s := file.MCPServers[mcpsetup.Name]; s.Command != "npx" || !slices.Equal(s.Args, served[1:]) {
				t.Fatalf("%+v", s)
			}
			blocks++
		}
		if blocks != 3 {
			t.Fatalf("%s: %d blocks", system, blocks)
		}
	}
	own := mcpsetup.Text("windows", []string{`C:\Program Files\nth agent\nth-agent.exe`, "mcp"}, nil, "", ui.Mode{})
	if !strings.Contains(own, `-- "C:\Program Files\nth agent\nth-agent.exe" mcp`) || !strings.Contains(own, `"command": "C:\\Program Files\\nth agent\\nth-agent.exe"`) {
		t.Fatal(own)
	}
}
