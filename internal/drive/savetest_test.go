package drive

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

const door = "/api/agent/saved-sessions"

// saver is a desk whose save_test reaches a stand-in NthCase, with a real session log and a real account folder.
type saver struct {
	*Desk
	p      *fakephone.Phone
	s      *standin.Server
	log    *sessionlog.Log
	folder string
	stderr bytes.Buffer
	said   strings.Builder // everything the AI tool was answered
}

func saves(t *testing.T) *saver {
	t.Helper()
	p := fakephone.New()
	d, _ := desk(t, p)
	v := &saver{Desk: d, p: p, s: standin.New(), folder: filepath.Join(t.TempDir(), "nth-agent")}
	v.log = &sessionlog.Log{Folder: sessionlog.Folder(v.folder), Now: time.Now, Session: func() sessionlog.Session { return sessionlog.Session{Agent: "9.9.9"} }}
	d.Log, d.Says = v.log, &v.stderr
	d.Account = &account.Account{Folder: v.folder, Version: "9.9.9", Through: v.s}
	// The session file is closed before t.TempDir removes its folder (cleanups run last-registered first): Windows will not
	// delete a file that is still open.
	t.Cleanup(func() { _ = v.log.Close() })
	return v
}

func (v *saver) call(t *testing.T, name string, args map[string]any) mcp.Answer {
	t.Helper()
	a := call(t, v.Desk, name, args)
	v.said.WriteString(string(asJSON(t, a)) + "\n")
	return a
}

// says compares a whole answer of save_test.
func (v *saver) says(t *testing.T, args map[string]any, failed bool, want string) {
	t.Helper()
	if a := v.call(t, "save_test", args); words(a) != want || a.Failed != failed {
		t.Errorf("save_test %s: failed=%v\n%s\nwant failed=%v\n%s", asJSON(t, args), a.Failed, words(a), failed, want)
	}
}

func (v *saver) elements(t *testing.T) string {
	t.Helper()
	return words(v.call(t, "elements", nil))
}

func (v *saver) signsIn(t *testing.T) {
	t.Helper()
	v.call(t, "open_app", map[string]any{"app": fakephone.Shop, "step": "open the shop"})                                             // 1
	v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "Email"), "text": "ada@example.com"})                               // 3
	v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "password field"), "text": "correct horse battery", "enter": true}) // 5
	v.p.Be(func() { v.p.Screen = "feed" })
	v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), `"Item 1"`)}) // 7
}

// connected links the computer, so that the next save goes to the door.
func (v *saver) connected(t *testing.T) {
	t.Helper()
	if a := v.call(t, "save_test", map[string]any{"name": "first"}); !strings.Contains(words(a), "https://nthcase.com/link?code=") {
		t.Fatal(words(a))
	}
	v.s.Connect()
}

// ── THE WHOLE CONVERSATION ───────────────────────────────────────────────────────────────────────────────────────────

func TestAnAIToolSavesATest(t *testing.T) { inThePhonesTime(t, anAIToolSavesATest) }

func anAIToolSavesATest(t *testing.T) {
	v := saves(t)
	v.says(t, map[string]any{"name": "Sign in"}, true, "There is nothing to save yet.\nOpen the app and use it first, then ask again.")
	v.signsIn(t)
	// THE NUMBER test_steps GIVES IS THE ONE THE SAVE THEN SAYS, though a text and its Enter are one line.
	if shown := words(v.call(t, "test_steps", nil)); !strings.HasPrefix(shown, "A test of com.example.shop, 4 steps:\n") || !strings.Contains(shown, "\n 5  Type a secret into the Password field, then press Enter\n 7  ") {
		t.Errorf("before it is saved:\n%s", shown)
	}
	touchedBefore := len(touched(v.p))
	args := map[string]any{"name": "Sign in and open Item 1"}
	v.says(t, args, false, "Nothing is saved yet. Open this link, check that it shows KTRW-4820, and connect NthCase. Then ask again: https://nthcase.com/link?code=KTRW-4820#app=com.example.shop")
	v.says(t, args, false, "Still waiting for you to finish in the browser. The code is KTRW-4820. Then ask again.")
	v.s.Connect()
	v.says(t, args, true, "Connected to Acme. Step 5 typed a secret. Which saved login is it? Shop has: Login (username, password).")
	args["secrets"] = []any{map[string]any{"step": 5.0, "login": "Login.password"}}
	args["checks"] = []any{map[string]any{"shows": "Item 1"}, map[string]any{"after": 3.0, "check": "the address is accepted"}}
	saved := `Connected to Acme. Saved "Sign in and open Item 1": 4 steps, 2 checks. Open it to run it: ` + standin.Page
	v.says(t, args, false, saved)
	v.says(t, args, false, saved) // asked twice: the same test
	if n := v.s.Tests(); n != 1 {
		t.Errorf("%d tests", n)
	}

	// WHAT WAS SENT is test_steps' steps, in the door's order, with the numbers the person sees beside it.
	var sent struct {
		PackageID, Platform, Name, AgentVersion string
		Steps                                   []struct {
			Order, Number                      int
			Kind, Instruction, Value, Selector string
			Secret                             bool
		}
		Checks []struct {
			After        int
			Shows, Check string
		}
	}
	requests := v.s.Requests(door)
	last := requests[len(requests)-2] // the one before the question where it stands
	if err := json.Unmarshal([]byte(last.Body), &sent); err != nil {
		t.Fatal(err)
	}
	shown := v.test(0, 0)
	if len(sent.Steps) != 4 || len(shown.Steps) != 4 || sent.PackageID != fakephone.Shop || sent.Platform != "Android" || sent.AgentVersion != "9.9.9" {
		t.Fatalf("sent %s", last.Body)
	}
	for i, step := range sent.Steps {
		is := shown.Steps[i]
		switch {
		case step.Order != i+1 || step.Number != is.Actions[0] || step.Kind != is.Kind || step.Selector != is.Selector || step.Secret:
			t.Errorf("step %d is sent as %+v", i+1, step)
		case step.Number == 5 && step.Kind == "type":
			if step.Value != "{{secret:Login.password}}" {
				t.Errorf("the password is sent as %q", step.Value)
			}
		case step.Value != is.Value || step.Instruction != is.Instruction:
			t.Errorf("step %d is sent as %+v", i+1, step)
		}
	}
	if len(sent.Checks) != 2 || sent.Checks[0].After != 4 || sent.Checks[0].Shows != "Item 1" || sent.Checks[1].After != 1 || sent.Checks[1].Check != "the address is accepted" {
		t.Errorf("checks are sent as %+v", sent.Checks)
	}

	if after := len(touched(v.p)); after != touchedBefore {
		t.Error("save_test touched the phone")
	}
	read, err := sessionlog.Last(sessionlog.Folder(v.folder))
	if err != nil || len(read.Entries) != 7 {
		t.Errorf("%d entries in the log, %v: save_test moves the numbers it is asked about", len(read.Entries), err)
	}
	v.keepsItsSecrets(t)
}

// keepsItsSecrets looks for every token, every device code and what was typed as a password, in all that the AI tool was told, in the session's
// log, on stderr, in the AI tool's own list of tools, and in what was sent to the door.
func (v *saver) keepsItsSecrets(t *testing.T) {
	t.Helper()
	places := map[string]string{"an answer": v.said.String(), "stderr": v.stderr.String()}
	err := filepath.WalkDir(v.folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == account.FileName {
			return err
		}
		held, err := os.ReadFile(path)
		places[entry.Name()] = string(held)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(places) < 3 {
		t.Fatal("there is no log to look in")
	}
	secrets := v.s.Secrets()
	if len(secrets) < 3 {
		t.Fatalf("only %d secrets were given out", len(secrets))
	}
	for where, text := range places {
		for _, secret := range append(secrets, "correct horse") {
			if strings.Contains(text, secret) {
				t.Errorf("a secret is in %s", where)
			}
		}
	}
	for _, r := range v.s.Requests("") {
		if strings.Contains(r.Body, "correct") || strings.Contains(r.Body, "horse") {
			t.Errorf("what was typed as a password was sent to %s", r.Path)
		}
		for _, secret := range secrets {
			if strings.Contains(r.Path, secret) || strings.HasPrefix(r.Path, door) && strings.Contains(r.Body, secret) {
				t.Errorf("a secret is in an address or a save: %s", r.Path)
			}
		}
	}
}

// Every way the sign-in and the door go wrong, with the secrets planted in what the server says too.
func TestNoAnswerHoldsASecret(t *testing.T) { inThePhonesTime(t, noAnswerHoldsASecret) }

func noAnswerHoldsASecret(t *testing.T) {
	v := saves(t)
	v.signsIn(t)
	save := func() { t.Helper(); v.call(t, "save_test", map[string]any{"name": "x"}) }
	save()
	for _, happens := range []func(){v.s.Cancel, v.s.RunOut, func() { v.s.Lose("/oauth/token") }, func() { v.s.Down(true) }} {
		happens()
		save()
		v.s.Down(false)
		save()
	}
	v.s.Connect()
	save()
	for _, path := range []string{"/oauth/token", door} {
		for _, status := range []int{200, 400, 500} {
			all := strings.Join(v.s.Secrets(), " ")
			v.s.Expire()
			v.s.Say(path, standin.Answer{Status: status, Body: `{"success":true,"message":"` + all + `","error":"` + all + `","error_description":"` + all + `","data":{"state":"ready","sentence":"Saved ` + all + `"}}`})
			save()
			save()
		}
	}
	v.s.Disconnect()
	save()
	v.keepsItsSecrets(t)
}

// ── WHAT IS REFUSED HERE, AND NOTHING SENT ───────────────────────────────────────────────────────────────────────────

func TestWhatCannotBeSavedIsNotSent(t *testing.T) { inThePhonesTime(t, whatCannotBeSavedIsNotSent) }

func whatCannotBeSavedIsNotSent(t *testing.T) {
	v := saves(t)
	v.signsIn(t)
	v.connected(t)
	v.says(t, map[string]any{"name": "x"}, true, "Connected to Acme. Step 5 typed a secret. Which saved login is it? Shop has: Login (username, password).")
	sent := len(v.s.Requests(""))

	check := func(fields map[string]any) map[string]any {
		return map[string]any{"name": "x", "checks": []any{fields}}
	}
	login := func(step float64, name string) map[string]any {
		return map[string]any{"name": "x", "secrets": []any{map[string]any{"step": step, "login": name}}}
	}
	notTyped := func(n string) string {
		return "Step " + n + " typed nothing that this test has, so it takes no saved login. Call test_steps to see the steps."
	}
	const asLogin = "A saved login is named as Login.password or Login.username: its name, a dot, and which of the two. Ask the person for its name, not for the password."
	const holdsSecret = "The name, a check or a login holds a text that was typed as a secret, so nothing was sent. Say it without that text."
	for _, c := range []struct {
		args map[string]any
		says string
	}{
		{map[string]any{}, "save_test needs name"},
		{map[string]any{"name": "x", "from": 9.0}, "There is no step 9: this session has steps 1 to 7."},
		{check(map[string]any{"after": 2.0, "shows": "Item 1"}), "Step 2 is not a step of this test, so nothing can be checked after it. Call test_steps to see the steps."},
		{check(map[string]any{"shows": "correct horse battery"}), holdsSecret},
		{check(map[string]any{"check": "that correct horse battery works"}), holdsSecret},
		{map[string]any{"name": "correct horse battery"}, holdsSecret},
		{map[string]any{"name": "x", "app": "correct horse battery"}, holdsSecret},
		{login(5, "correct horse battery"), holdsSecret},
		{login(1, "Login.password"), notTyped("1")},
		{login(7, "Login.password"), notTyped("7")},
		{login(99, "Login.password"), notTyped("99")},
		{login(5, "hunter2"), asLogin},
		{login(5, "Login.secret"), asLogin},
		{login(5, ".password"), asLogin},
		{login(5, "a}}{{b.password"), asLogin},
		// AN AI TOOL CANNOT ADD A STEP, A KIND, AN ADDRESS OR A FIELD: there is no argument for one, at the top or in a list.
		{map[string]any{"name": "x", "steps": []any{map[string]any{"kind": "openUrl", "value": "https://example.com"}}}, "save_test"},
		{map[string]any{"name": "x", "url": "https://example.com"}, "save_test"},
		{check(map[string]any{"shows": "a", "selector": "//x"}), "save_test: checks"},
		{check(map[string]any{"shows": "a", "after": "three"}), "save_test: checks"},
		{map[string]any{"name": "x", "checks": []any{"the total"}}, "each of checks must be an object"},
		{map[string]any{"name": "x", "checks": "the total"}, "a list"},
		{map[string]any{"name": "x", "secrets": []any{map[string]any{"step": 5.0}}}, "save_test: secrets needs login"},
		{map[string]any{"name": "x", "secrets": []any{map[string]any{"step": 5.0, "login": "Login.password", "value": "y"}}}, "save_test: secrets"},
	} {
		a := v.call(t, "save_test", c.args)
		if !a.Failed || !strings.Contains(words(a), c.says) {
			t.Errorf("%s: failed=%v %s\nwant %s", asJSON(t, c.args), a.Failed, words(a), c.says)
		}
	}

	// A TEST WITH A HOLE IS REFUSED IN test_steps' OWN WORDS.
	v.p.Be(func() { v.p.Screen = "web" })
	v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), `"Pay"`)})   // 9, inside a web page
	v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), `"Close"`)}) // 11
	a := v.call(t, "save_test", map[string]any{"name": "x"})
	if !a.Failed || !strings.HasPrefix(words(a), "Step 9 was inside a web page, where these steps cannot find anything again.") || !strings.HasSuffix(words(a), "give to 8.") ||
		!strings.HasSuffix(words(v.call(t, "test_steps", nil)), words(a)) {
		t.Errorf("a hole: %s", words(a))
	}
	if after := len(v.s.Requests("")); after != sent {
		t.Errorf("%d requests were sent for what is refused here", after-sent)
	}
	// Before the hole it is whole, and goes.
	v.says(t, map[string]any{"name": "x", "to": 8.0, "secrets": login(5, "Login.password")["secrets"]}, false,
		`Connected to Acme. Saved "x": 4 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: `+standin.Page)
	v.keepsItsSecrets(t)
}

func TestAnAppThatWasNotOpenedIsNotSaved(t *testing.T) {
	inThePhonesTime(t, anAppThatWasNotOpenedIsNotSaved)
}

func anAppThatWasNotOpenedIsNotSaved(t *testing.T) {
	v := saves(t)
	v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "Email"), "text": "ada"})
	v.says(t, map[string]any{"name": "x"}, true, notOpened)
	if n := len(v.s.Requests("")); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// What the AI tool called a step, or wrote into a screen's words, is nowhere in a save.
func TestOnlyWhatWasDoneIsSent(t *testing.T) { inThePhonesTime(t, onlyWhatWasDoneIsSent) }

func onlyWhatWasDoneIsSent(t *testing.T) {
	v := saves(t)
	v.call(t, "open_app", map[string]any{"app": fakephone.Shop, "step": "MADE UP"})
	v.call(t, "type", map[string]any{"id": idOf(t, v.elements(t), "Email"), "text": "ada", "step": "MADE UP"})
	v.connected(t)
	if a := v.call(t, "save_test", map[string]any{"name": "x"}); a.Failed {
		t.Fatal(words(a))
	}
	for _, r := range v.s.Requests("") {
		if strings.Contains(r.Body, "MADE UP") || strings.Contains(r.Body, fakephone.Serial) {
			t.Errorf("sent %s", r.Body)
		}
	}
}

// A session that never calls save_test asks NthCase nothing and leaves no account file.
func TestWithoutSaveTestNothingIsAskedOrWritten(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := saves(t)
		v.signsIn(t)
		v.call(t, "test_steps", nil)
		v.call(t, "screen", nil)
		_ = v.log.Close()
		files, err := os.ReadDir(v.folder)
		if err != nil || len(files) != 1 || len(v.s.Requests("")) != 0 {
			t.Errorf("%v %v, %d requests", files, err, len(v.s.Requests("")))
		}
	})
}
