//go:build darwin || linux

package main

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// THE QUESTIONS, ASKED OF A REAL TERMINAL (a pseudo-terminal): what a person sees, and what is kept.

// person types at a terminal and reads its screen.
type person struct {
	t      *testing.T
	screen *os.File
	mu     sync.Mutex
	seen   bytes.Buffer
}

func atATerminal(t *testing.T) (*os.File, *person) {
	t.Helper()
	terminal, screen := openTerminal(t)
	if err := unix.IoctlSetWinsize(int(terminal.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 100}); err != nil {
		t.Fatal(err)
	}
	p := &person{t: t, screen: screen}
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := screen.Read(buffer)
			p.mu.Lock()
			p.seen.Write(buffer[:n])
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { terminal.Close() })
	return terminal, p
}

func (p *person) sees() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen.String()
}

// waitsFor waits until the screen shows text, count times.
func (p *person) waitsFor(text string, count int) {
	p.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		if strings.Count(p.sees(), text) >= count {
			return
		}
	}
	p.t.Errorf("the screen never showed %q %d time(s):\n%s", text, count, p.sees())
}

func (p *person) types(line string) {
	if _, err := p.screen.WriteString(line + "\n"); err != nil {
		p.t.Error(err)
	}
}

func asks(t *testing.T, terminal *os.File, within time.Duration, args ...string) platforms.Decision {
	t.Helper()
	inv, _ := parse(args, verbs, terminal, terminal)
	if inv == nil {
		t.Fatalf("%v: not parsed", args)
	}
	d, code := choosePlatforms(inv, choosing{in: terminal, out: terminal, errOut: terminal, mayAsk: true, within: within})
	if code != -1 {
		t.Fatalf("%v: exit %d", args, code)
	}
	return d
}

func TestTheQuestionIsAskedOnceAndItsAnswerKept(t *testing.T) {
	for typed, want := range map[string]string{"1": "android", "iPhone": "iphone", "3": "both", " Android ": "android"} {
		dir := onSystem(t, "darwin")
		terminal, person := atATerminal(t)
		go func() { person.waitsFor("Type 1, 2 or 3: ", 1); person.types(typed) }()
		if d := asks(t, terminal, 0, "doctor"); d.Word() != want || d.By != platforms.Told {
			t.Fatalf("%q is %s, got %+v", typed, want, d)
		}
		if kept := state.LoadPlatforms(dir); kept != want {
			t.Fatalf("%q: kept %q, want %q", typed, kept, want)
		}
		if d := asks(t, terminal, 0, "connect"); d.Word() != want {
			t.Fatalf("the second run: %+v", d)
		}
		if n := strings.Count(person.sees(), "Which phones will this computer run tests on?"); n != 1 {
			t.Fatalf("asked %d times, want once:\n%s", n, person.sees())
		}
	}
}

// doctor takes "none, only my AI tool" for an answer: it chooses nothing, so no run is planned for, and keeps nothing.
func TestAPersonWhoWantsOnlyTheirAIToolSaysSo(t *testing.T) {
	dir := onSystem(t, "darwin")
	terminal, person := atATerminal(t)
	go func() {
		person.waitsFor("  4  none, I only want my AI tool to use my phone", 1)
		person.waitsFor("Type 1, 2, 3 or 4: ", 1)
		person.types("nokia")
		person.waitsFor("3 is both, 4 is none: ", 1)
		person.types("4")
	}()
	d := askedOrSystem(choosing{in: terminal, out: terminal, errOut: terminal, mayAsk: true, aiTool: true}, true)
	if d.Decided() || state.LoadPlatforms(dir) != "" || strings.Contains(person.sees(), "No answer") {
		t.Fatalf("%+v:\n%s", d, person.sees())
	}
}

func TestAWrongAnswerIsAskedAgainAndThenLetBe(t *testing.T) {
	dir := onSystem(t, "darwin")
	terminal, person := atATerminal(t)
	go func() {
		person.waitsFor("Type 1, 2 or 3: ", 1)
		person.types("nokia")
		person.waitsFor("1 is Android, 2 is iPhone, 3 is both: ", 1)
		person.types("2")
	}()
	if d := asks(t, terminal, 0, "doctor"); d.Word() != "iphone" {
		t.Fatalf("%+v:\n%s", d, person.sees())
	}

	dir = onSystem(t, "darwin")
	terminal, other := atATerminal(t)
	go func() {
		other.waitsFor("Type 1, 2 or 3: ", 1)
		for i := 1; i <= 3; i++ {
			other.types("nokia")
			if i < 3 {
				other.waitsFor("1 is Android, 2 is iPhone, 3 is both: ", i)
			}
		}
	}()
	if d := asks(t, terminal, 0, "doctor"); d.Decided() || state.LoadPlatforms(dir) != "" {
		t.Fatalf("three wrong answers decide nothing: %+v", d)
	}
	other.waitsFor("nothing was kept", 1)
}

// connect was started where nobody is looking: it goes on without an answer.
func TestConnectDoesNotWaitForeverForAnAnswer(t *testing.T) {
	onSystem(t, "darwin")
	terminal, person := atATerminal(t)
	if d := asks(t, terminal, 20*time.Millisecond, "connect"); d.Decided() {
		t.Fatalf("%+v", d)
	}
	person.waitsFor("No answer, so nothing was kept", 1)
}

func TestOnlyAMacAsks(t *testing.T) {
	for _, system := range []string{"linux", "windows"} {
		dir := onSystem(t, system)
		terminal, person := atATerminal(t)
		if d := asks(t, terminal, 0, "doctor"); d != (platforms.Decision{By: platforms.System, Android: true}) {
			t.Fatalf("%s serves Android phones only: %+v", system, d)
		}
		if person.sees() != "" || state.LoadPlatforms(dir) != "" {
			t.Fatalf("%s: nothing is asked and nothing kept: %q", system, person.sees())
		}
	}
}

// A SECRET IS NEVER SHOWN: the echo is off from the question to the Enter, and back on after it.
func TestTheTokenIsAskedForAndNeverShown(t *testing.T) {
	terminal, person := atATerminal(t)
	const secret = "a-token-nobody-may-read"
	go func() {
		person.waitsFor("Agent token (not shown as you type): ", 1)
		person.types("") // Enter by mistake: asked again
		person.waitsFor("Agent token (not shown as you type): ", 2)
		person.types("  " + secret + " ")
	}()
	if got := askToken(terminal, terminal); got != secret {
		t.Fatalf("the token was not read as typed (%d characters)", len(got))
	}
	person.screen.Write([]byte("x")) // a key after it: the echo is back
	person.waitsFor("x", 1)
	if strings.Contains(person.sees(), secret) {
		t.Fatal("the token was shown on the screen")
	}
	if !strings.Contains(person.sees(), "not saved") || !strings.Contains(person.sees(), "Settings → Agent tokens") {
		t.Fatalf("where it is found and what becomes of it is said:\n%s", person.sees())
	}
	if echoes := readEcho(t, terminal); !echoes {
		t.Fatal("the terminal's echo was left off")
	}
}

func readEcho(t *testing.T, terminal *os.File) bool {
	t.Helper()
	settings, err := unix.IoctlGetTermios(int(terminal.Fd()), readTermios)
	if err != nil {
		t.Fatal(err)
	}
	return settings.Lflag&unix.ECHO != 0
}
