package wda_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// connect stopped an idle WebDriverAgent by asking it to end itself, and on a real iPhone it crashed as it did so: five stops, five
// crash reports on the person's phone. It is now ended from outside, by Apple's own devicectl: the process of the declared bundle
// id, and no other. When devicectl cannot do it, it is asked as before.

// phone is an iPhone behind a stand-in devicectl: its apps by bundle id with each one's folder, and its processes.
type phone struct {
	apps      map[string]string
	processes map[int]string
	fails     string            // the devicectl command that refuses: "apps", "processes" or "terminate"
	hangs     string            // the one that never answers
	garbled   string            // the one that says it worked and answers with something else
	missing   bool              // there is no devicectl
	ended     []string          // the pids it was told to end
	states    []wda.RunnerState // what WebDriverAgent says each time it is looked at; the last one stays
	looks     int
	asked     int // how often WebDriverAgent was asked to end itself
	folders   []string
}

const bundleFolder = "file:///private/var/containers/Bundle/Application/"

func aPhone() *phone {
	return &phone{
		apps: map[string]string{
			"com.example.WebDriverAgentRunner.xctrunner":           bundleFolder + "AAAA/WebDriverAgentRunner-Runner.app/",
			"com.example.WebDriverAgentRunner2.xctrunner":          bundleFolder + "BBBB/WebDriverAgentRunner-Runner.app/",
			"com.example.WebDriverAgentRunner":                     bundleFolder + "CCCC/WebDriverAgentRunner-Runner.app/",
			"com.example.WebDriverAgentRunner.xctrunner.xctrunner": bundleFolder + "DDDD/WebDriverAgentRunner-Runner.app/",
			"org.com.example.WebDriverAgentRunner.xctrunner":       bundleFolder + "EEEE/WebDriverAgentRunner-Runner.app/",
			"com.example.shop": bundleFolder + "FFFF/My%20Shop.app/",
		},
		processes: map[int]string{
			1:   "file:///sbin/launchd",
			201: bundleFolder + "BBBB/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner",
			202: bundleFolder + "AAAA/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner",
			203: bundleFolder + "CCCC/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner",
			204: bundleFolder + "DDDD/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner",
			205: bundleFolder + "EEEE/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner",
			206: bundleFolder + "FFFF/My%20Shop.app/My%20Shop",
			207: bundleFolder + "AAAA/WebDriverAgentRunner-Runner.app/PlugIns/Other.appex/Other",
		},
		states: []wda.RunnerState{wda.RunnerIdle},
	}
}

func (p *phone) devicectl(ctx context.Context, name string, args ...string) (string, int, error) {
	if p.missing {
		return "xcrun: error: unable to find utility \"devicectl\"", 72, errors.New("exit status 72")
	}
	line := name + " " + strings.Join(args, " ")
	command := ""
	for command = range map[string]string{"apps": "", "processes": "", "terminate": ""} {
		if slices.Contains(args, command) {
			break
		}
	}
	if !strings.HasPrefix(line, "xcrun devicectl device ") || !strings.Contains(line, " --device "+phoneID) {
		return "unknown: " + line, 64, errors.New("exit status 64")
	}
	switch command {
	case p.hangs:
		<-ctx.Done()
		return "", -1, ctx.Err()
	case p.fails:
		return "ERROR: The operation couldn’t be completed.", 1, errors.New("exit status 1")
	}
	var result map[string]any
	switch command {
	case "apps":
		var apps []map[string]any
		for id, folder := range p.apps {
			apps = append(apps, map[string]any{"bundleIdentifier": id, "url": folder})
		}
		result = map[string]any{"apps": apps}
	case "processes":
		var running []map[string]any
		for pid, program := range p.processes {
			running = append(running, map[string]any{"processIdentifier": pid, "executable": program})
		}
		running = append(running, map[string]any{"processIdentifier": 0}) // one the phone names no program for
		result = map[string]any{"runningProcesses": running}
	case "terminate":
		p.ended = append(p.ended, args[slices.Index(args, "--pid")+1])
		return "", 0, nil
	}
	answer, _ := json.Marshal(map[string]any{"result": result})
	if p.garbled == command {
		answer = []byte("{}")
	}
	path := args[slices.Index(args, "--json-output")+1]
	p.folders = append(p.folders, filepath.Dir(path))
	return "", 0, os.WriteFile(path, answer, 0o600)
}

const phoneID = "00008140-0000C0FFEE0000A1"

func (p *phone) end(t *testing.T, declared string) error {
	t.Helper()
	err := wda.EndIdle(t.Context(), phoneID, declared, p.devicectl,
		func() wda.RunnerState {
			state := p.states[min(p.looks, len(p.states)-1)]
			p.looks++
			return state
		},
		func() error { p.asked++; return nil })
	for _, folder := range p.folders {
		if _, there := os.Stat(folder); there == nil {
			t.Errorf("devicectl's answer is left behind in %s", folder)
		}
	}
	return err
}

func TestAnIdleHelperIsEndedFromOutsideAndNoOtherAppIs(t *testing.T) {
	for _, declaredAs := range []string{"com.example.WebDriverAgentRunner", "com.example.WebDriverAgentRunner.xctrunner"} {
		p := aPhone()
		if err := p.end(t, declaredAs); err != nil || !slices.Equal(p.ended, []string{"202"}) || p.asked != 0 || p.looks != 1 {
			t.Errorf("declared as %s: %v; ended %v, asked itself %d times, looked %d times", declaredAs, err, p.ended, p.asked, p.looks)
		}
	}
	// The same folder, spelled without the link macOS shows it behind.
	p := aPhone()
	p.processes[202] = "/var/containers/Bundle/Application/AAAA/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner"
	if err := p.end(t, "com.example.WebDriverAgentRunner"); err != nil || !slices.Equal(p.ended, []string{"202"}) {
		t.Errorf("another spelling of the folder: %v, ended %v", err, p.ended)
	}
	p = aPhone()
	if err := p.end(t, "com.example.WebDriverAgentRunner2"); err != nil || !slices.Equal(p.ended, []string{"201"}) {
		t.Errorf("the other one declared: %v, ended %v", err, p.ended)
	}
}

func TestAHelperThatIsNotIdleAtTheSecondLookIsLeftAlone(t *testing.T) {
	for _, state := range []wda.RunnerState{wda.RunnerInUse, wda.RunnerUnknown, wda.RunnerNotListening} {
		for _, fails := range []string{"", "apps", "terminate"} { // and before it is asked to end itself
			p := aPhone()
			p.states, p.fails = []wda.RunnerState{state}, fails
			if fails == "terminate" {
				p.states = []wda.RunnerState{wda.RunnerIdle, state}
			}
			if err := p.end(t, "com.example.WebDriverAgentRunner"); !errors.Is(err, wda.ErrNotIdle) || len(p.ended)+p.asked != 0 {
				t.Errorf("%s, devicectl refusing %q: %v; ended %v, asked itself %d times", state, fails, err, p.ended, p.asked)
			}
		}
	}
}

func TestAHelperThatIsNotFoundIsNotGuessedAt(t *testing.T) {
	for name, c := range map[string]struct {
		declared string
		change   func(*phone)
	}{
		"nothing declared":             {"", func(*phone) {}},
		"not among the phone's apps":   {"com.example.Another", func(*phone) {}},
		"there, and not running":       {"com.example.WebDriverAgentRunner", func(p *phone) { delete(p.processes, 202) }},
		"running twice":                {"com.example.WebDriverAgentRunner", func(p *phone) { p.processes[301] = p.processes[202] }},
		"only the start of its name":   {"com.example.WebDriverAgent", func(*phone) {}},
		"another way to write it":      {"COM.example.WebDriverAgentRunner", func(*phone) {}},
		"the phone names no folder":    {"com.example.WebDriverAgentRunner", func(p *phone) { p.apps["com.example.WebDriverAgentRunner.xctrunner"] = "" }},
		"its folder is the whole disk": {"com.example.WebDriverAgentRunner", func(p *phone) { p.apps["com.example.WebDriverAgentRunner.xctrunner"] = "file:///" }},
	} {
		p := aPhone()
		c.change(p)
		if err := p.end(t, c.declared); err == nil || errors.Is(err, wda.ErrNotIdle) || len(p.ended)+p.asked != 0 {
			t.Errorf("%s: %v; ended %v, asked itself %d times", name, err, p.ended, p.asked)
		}
	}
}

func TestWithoutDevicectlTheHelperIsAskedAsBefore(t *testing.T) {
	changes := map[string]func(*phone){"missing": func(p *phone) { p.missing = true }}
	for _, command := range []string{"apps", "processes", "terminate"} {
		changes[command+" refused"] = func(p *phone) { p.fails = command }
		if command != "terminate" {
			changes[command+" answered with something else"] = func(p *phone) { p.garbled = command }
		}
	}
	for name, change := range changes {
		p := aPhone()
		change(p)
		if err := p.end(t, "com.example.WebDriverAgentRunner"); err != nil || len(p.ended) != 0 || p.asked != 1 {
			t.Errorf("%s: %v; ended %v, asked itself %d times", name, err, p.ended, p.asked)
		}
	}
}

func TestADevicectlThatHangsCostsNoHeartbeat(t *testing.T) {
	if wda.EndWithin() > 5*time.Second {
		t.Fatalf("a stop may take %s: the farm gives a machine up after 30 s of silence, and a heartbeat is due every 10", wda.EndWithin())
	}
	limit := wda.EndWithin()
	wda.SetEndWithin(50 * time.Millisecond)
	t.Cleanup(func() { wda.SetEndWithin(limit) })
	for _, command := range []string{"apps", "processes", "terminate"} {
		p := aPhone()
		p.hangs = command
		began := time.Now()
		if err := p.end(t, "com.example.WebDriverAgentRunner"); err != nil || p.asked != 1 || time.Since(began) > 2*time.Second {
			t.Errorf("%s: %v; asked itself %d times after %s", command, err, p.asked, time.Since(began))
		}
	}
}

// A program that runs out of time ends with everything it started, and what it started cannot hold the agent up.
func TestAProgramThatRunsOutOfTimeEndsWithItsChildren(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("this needs /bin/sh, and the programs the agent runs this way are a Mac's")
	}
	file := filepath.Join(t.TempDir(), "child")
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, _, err := wda.Exec(ctx, "/bin/sh", "-c", `sleep 60 & echo $! > "$0.new"; mv "$0.new" "$0"; wait`, file)
	if took := time.Since(began); err == nil || took > 5*time.Second {
		t.Fatalf("it ended after %s with %v", took, err)
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(text)))
	for end := time.Now().Add(5 * time.Second); running(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("its child %d still runs", pid)
		}
	}
}

func TestAProgramsAnswerIsReadWithHowItEnded(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("this needs /bin/sh")
	}
	if said, code, err := wda.Exec(t.Context(), "/bin/sh", "-c", "echo yes; echo no >&2; exit 3"); said != "yes\nno\n" || code != 3 || err == nil {
		t.Errorf("%q %d %v", said, code, err)
	}
	if _, _, err := wda.Exec(t.Context(), filepath.Join(t.TempDir(), "nothing")); err == nil {
		t.Error("a program that is not there ran")
	}
}
