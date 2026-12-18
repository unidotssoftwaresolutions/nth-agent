package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// NO TEST OF THIS PACKAGE READS OR WRITES THE CHOICE OF WHOEVER RUNS THEM: until a test names a folder there is none.
func init() { choiceIn = func() (string, error) { return os.DevNull, nil } }

// onSystem makes this the named system, with an empty state folder of its own, and says where that is.
func onSystem(t *testing.T, system string) string {
	t.Helper()
	dir, beforeSystem, beforeIn := t.TempDir(), thisSystem, choiceIn
	thisSystem, choiceIn = system, func() (string, error) { return dir, nil }
	t.Cleanup(func() { thisSystem, choiceIn = beforeSystem, beforeIn })
	return dir
}

func chosen(t *testing.T, args ...string) (platforms.Decision, int, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	inv, code := parse(args, verbs, &out, &errOut)
	if inv == nil {
		t.Fatalf("%v: refused by the parser (%d): %s", args, code, errOut.String())
	}
	d, code := choosePlatforms(inv, choosing{in: strings.NewReader("1\n"), out: &out, errOut: &errOut, mayAsk: true})
	if out.Len() != 0 {
		t.Fatalf("%v: asked away from a terminal: %s", args, out.String())
	}
	return d, code, errOut.String()
}

// THE ORDER THINGS DECIDE IN: --platforms, which is kept; --skip, for this run alone; what was kept; and nothing.
func TestWhatDecidesWhichPhonesThisComputerIsFor(t *testing.T) {
	dir := onSystem(t, "darwin")

	if d, _, _ := chosen(t, "doctor"); d.Decided() {
		t.Fatalf("nothing was said, and nobody can be asked: undecided, got %+v", d)
	}
	if d, code, _ := chosen(t, "doctor", "--platforms", "iphone"); code != -1 || d != (platforms.Decision{By: platforms.Told, IOS: true}) {
		t.Fatalf("--platforms decides: %+v (%d)", d, code)
	}
	if kept := state.LoadPlatforms(dir); kept != "iphone" {
		t.Fatalf("--platforms is kept, got %q", kept)
	}
	if d, _, _ := chosen(t, "connect"); d != (platforms.Decision{By: platforms.Told, IOS: true}) {
		t.Fatalf("the kept choice decides the next run, and every command's: %+v", d)
	}
	if d, _, _ := chosen(t, "doctor", "--platforms", "both"); !d.Android || !d.IOS {
		t.Fatalf("a new choice replaces the old one: %+v", d)
	}
	if d, _, _ := chosen(t, "doctor", "--skip", "ios"); d != (platforms.Decision{By: platforms.Skipped, Android: true}) {
		t.Fatalf("--skip decides this run: %+v", d)
	}
	if kept := state.LoadPlatforms(dir); kept != "both" {
		t.Fatalf("--skip changes nothing that is kept, got %q", kept)
	}
	if d, _, _ := chosen(t, "connect", "--skip", "android,ios"); !d.Decided() || d.Android || d.IOS || len(d.Skips()) != 2 {
		t.Fatalf("both skipped: no phone of this computer's, as before: %+v", d)
	}
}

// Off a Mac, iPhones are refused in words; a kept "both" is read as what this system can serve.
func TestOffAMacIPhonesAreRefusedAndNothingIsKept(t *testing.T) {
	for _, system := range []string{"linux", "windows"} {
		dir := onSystem(t, system)
		for _, typed := range []string{"iphone", "both"} {
			_, code, said := chosen(t, "doctor", "--platforms", typed)
			if code != exitMistake || !strings.Contains(said, "iPhones need a Mac") || !strings.Contains(said, "doctor --platforms android") {
				t.Errorf("%s, %s: exit %d, %s", system, typed, code, said)
			}
			if kept := state.LoadPlatforms(dir); kept != "" {
				t.Errorf("%s: a refused choice was kept: %q", system, kept)
			}
		}
		if err := state.SavePlatforms(dir, "both"); err != nil {
			t.Fatal(err)
		}
		if d, _, _ := chosen(t, "connect"); d != (platforms.Decision{By: platforms.Told, Android: true}) {
			t.Errorf("%s: a kept both is Android here: %+v", system, d)
		}
		if err := state.SavePlatforms(dir, "iphone"); err != nil {
			t.Fatal(err)
		}
		if d, _, _ := chosen(t, "connect"); d.Decided() {
			t.Errorf("%s: a kept iphone decides nothing here: %+v", system, d)
		}
	}
}

func TestAWordThatIsNoPlatformIsRefused(t *testing.T) {
	dir := onSystem(t, "darwin")
	if _, code, said := chosen(t, "connect", "--platforms", "nokia"); code != exitMistake || !strings.Contains(said, "is not android, iphone or both") {
		t.Fatalf("exit %d: %s", code, said)
	}
	if err := state.SavePlatforms(dir, "nokia"); err != nil {
		t.Fatal(err)
	}
	if d, code, _ := chosen(t, "doctor"); code != -1 || d.Decided() {
		t.Fatalf("a file that holds no answer is no answer, and stops nothing: %+v (%d)", d, code)
	}
}

// A choice that cannot be written is said, and this run uses it.
func TestAChoiceThatCannotBeKeptIsSaidAndUsed(t *testing.T) {
	onSystem(t, "darwin")
	choiceIn = func() (string, error) { return os.DevNull, nil }
	d, code, said := chosen(t, "doctor", "--platforms", "android")
	if code != -1 || !d.Android || !strings.Contains(said, "could not be kept") {
		t.Fatalf("%+v (%d): %s", d, code, said)
	}
}

// Nobody is there to ask, so connect says where the token goes, and no line to type a secret into.
func TestWithNoTerminalConnectRefusesWithoutATokenAndPrintsNoPromptLine(t *testing.T) {
	onSystem(t, "darwin")
	t.Setenv("NTH_AGENT_TOKEN", "")
	var out, errOut bytes.Buffer
	if code := run([]string{"connect"}, strings.NewReader("typed-into-a-pipe\n"), &out, &errOut); code != exitMistake {
		t.Fatalf("exit %d", code)
	}
	said := strings.Join(strings.Fields(errOut.String()), " ")
	if !strings.Contains(said, "in a terminal and it asks for the token, without showing it") || !strings.Contains(said, "NTH_AGENT_TOKEN") {
		t.Fatalf("what to do, in a terminal and in a service: %s", said)
	}
	for _, bad := range []string{"printf", "read -rs", "typed-into-a-pipe"} {
		if strings.Contains(out.String()+errOut.String(), bad) {
			t.Fatalf("%q must not be printed: %s%s", bad, out.String(), errOut.String())
		}
	}
}
