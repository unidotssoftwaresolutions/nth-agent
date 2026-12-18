//go:build darwin || linux

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// connectAtATerminal runs the whole connect command at a terminal, as a person does, against a farm of this test's own. The
// farm refuses the first heartbeat, which ends the run. No phone tool is on PATH and the home folder is empty.
func connectAtATerminal(t *testing.T, field string, types func(*person)) (screen, kept string) {
	t.Helper()
	onSystem(t, "darwin")
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "PATH"} {
		t.Setenv(name, home)
	}
	for _, name := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT", "NTH_AGENT_APPIUM", "NTH_AGENT_FARM", "NTH_AGENT_BROWSERSTACK_USER", "NTH_AGENT_BROWSERSTACK_KEY", "NTH_AGENT_BROWSERSTACK_DEVICE"} {
		t.Setenv(name, "")
	}
	t.Setenv("NTH_AGENT_TOKEN", "a-token-of-this-test")
	choiceIn = state.ConfigDir

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/heartbeat") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":{"nodeId":"n"` + field + `}}`))
	}))
	defer server.Close()

	terminal, person := atATerminal(t)
	done := make(chan int, 1)
	go func() { done <- run([]string{"connect", "--farm", server.URL}, terminal, terminal, terminal) }()
	types(person)
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatalf("connect did not end:\n%s", person.sees())
	}
	dir, _ := state.ConfigDir()
	return person.sees(), state.LoadPlatforms(dir)
}

const theQuestion = "Which phones will this computer run tests on?"

// THE FARM SAID, SO NOBODY IS ASKED, and the first screen says which phones and why.
func TestAFirstConnectAsksNothingWhenTheFarmSays(t *testing.T) {
	screen, kept := connectAtATerminal(t, `,"workspacePlatforms":["android"]`, func(p *person) { p.waitsFor("Serves", 1) })
	if strings.Contains(screen, theQuestion) || kept != "" {
		t.Fatalf("asked, or kept %q as a person's choice:\n%s", kept, screen)
	}
	if !strings.Contains(screen, "which your workspace tests") || !strings.Contains(screen, "--platforms changes it") {
		t.Fatalf("the line that says why is missing:\n%s", screen)
	}
}

// THE FARM DID NOT SAY, so the person is asked, as before — after the farm took this machine, and before the first screen.
func TestAFirstConnectAsksWhenTheFarmDoesNotSay(t *testing.T) {
	screen, kept := connectAtATerminal(t, "", func(p *person) {
		p.waitsFor("Type 1, 2 or 3: ", 1)
		p.types("1")
		p.waitsFor("Serves", 1)
	})
	if strings.Count(screen, theQuestion) != 1 || kept != "android" {
		t.Fatalf("asked once and kept, got %q:\n%s", kept, screen)
	}
	if asked, serves := strings.Index(screen, theQuestion), strings.Index(screen, "Serves"); asked > serves {
		t.Fatalf("the question comes before the first screen:\n%s", screen)
	}
}

// A stop while the question is on the screen ends it, without a word about an answer.
func TestAStopEndsTheQuestion(t *testing.T) {
	onSystem(t, "darwin")
	terminal, person := atATerminal(t)
	stop := make(chan struct{})
	go func() { person.waitsFor("Type 1, 2 or 3: ", 1); close(stop) }()
	if d := askedOrSystem(choosing{in: terminal, out: terminal, errOut: terminal, mayAsk: true, stop: stop}, true); d.Decided() {
		t.Fatalf("%+v", d)
	}
	if strings.Contains(person.sees(), "No answer") {
		t.Fatalf("a stop is not a missing answer:\n%s", person.sees())
	}
}
