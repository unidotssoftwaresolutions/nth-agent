package drive

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// steps asks for the test and compares its whole answer.
func steps(t *testing.T, d *Desk, args map[string]any, want string) {
	t.Helper()
	if got := works(t, d, "test_steps", args); got != strings.TrimSpace(want) {
		t.Errorf("test_steps %s says:\n%s\nwant\n%s", asJSON(t, args), got, strings.TrimSpace(want))
	}
}

// ── A LONG SESSION, AND WHAT IT IS AS A TEST ─────────────────────────────────────────────────────────────────────────

func TestASessionIsShownAsATest(t *testing.T) { inThePhonesTime(t, aSessionIsShownAsATest) }

func aSessionIsShownAsATest(t *testing.T) {
	p := fakephone.New()
	d, log := desk(t, p)
	look := func() string { return works(t, d, "elements", nil) }

	steps(t, d, nil, "There is nothing to save yet.\nOpen the app and use it first, then ask again.")
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop})                                                                         // 1
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "Email"), "text": "ada"})                                                     // 3
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "Email"), "text": "@example.com"})                                            // 5
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "password field"), "text": "correct horse", "enter": true, "step": "get in"}) // 7
	refuses(t, d, "tap", map[string]any{"id": "a1"})                                                                                       // 8: an old id
	works(t, d, "tap", map[string]any{"x": 231.0, "y": 90.0}, "Nothing on the screen changed.")                                            // 9
	p.Be(func() { p.Screen = "feed" })
	works(t, d, "scroll", map[string]any{"direction": "down"})            // 10
	works(t, d, "scroll", map[string]any{"direction": "down"})            // 11
	works(t, d, "tap", map[string]any{"id": idOf(t, look(), `"Item 8"`)}) // 13
	p.Be(func() { p.Screen = "web" })
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "Name on card"), "text": "Ada Lovelace"}) // 15
	works(t, d, "tap", map[string]any{"id": idOf(t, look(), `"Pay"`)})                                 // 17
	works(t, d, "tap", map[string]any{"id": idOf(t, look(), `"Close"`)})                               // 19, the app's own button above the page

	before := ran(p)
	steps(t, d, nil, `
A test of com.example.shop, 6 steps:
   3, 5  Type ada@example.com into the Email field
      7  Type a secret into the Password field, then press Enter
 10, 11  Scroll down the list until Item 8 shows
     13  Tap the Item 8 button
     19  Tap the Close button
Left out: 8, a tap that did not work; 9, a tap that changed nothing; 15, a typed text inside a web page; 17, a tap inside a web page.
Step 7 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet.
Steps 15 and 17 were inside a web page, where these steps cannot find anything again. The steps after that would start on a screen the test never reaches. Record this part with NthCase's Recorder instead, or end before it: give to 14.`)
	steps(t, d, map[string]any{"to": 14.0}, `
A test of com.example.shop, 5 steps:
   3, 5  Type ada@example.com into the Email field
      7  Type a secret into the Password field, then press Enter
 10, 11  Scroll down the list until Item 8 shows
     13  Tap the Item 8 button
Left out: 8, a tap that did not work; 9, a tap that changed nothing.
Step 7 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`)
	if after := ran(p); len(after) != len(before) {
		t.Errorf("test_steps touched the phone: %q", after[len(before):])
	}

	// THE LOG SAYS WHICH STEPS WERE IN THE PAGE, and test_steps itself is not in it.
	var web []int
	for i, e := range log.entries {
		if e.InWebPage {
			web = append(web, i+1)
		}
		if e.Tool == "test_steps" {
			t.Error("test_steps is in the log, so the numbers move each time it is asked")
		}
	}
	if len(log.entries) != 19 || len(web) != 2 || web[0] != 15 || web[1] != 17 {
		t.Errorf("%d entries, in a web page: %v", len(log.entries), web)
	}
}

func TestWhatATestCannotDoIsNamed(t *testing.T) { inThePhonesTime(t, whatATestCannotDoIsNamed) }

func whatATestCannotDoIsNamed(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	tap := func(what string) {
		t.Helper()
		works(t, d, "tap", map[string]any{"id": idOf(t, works(t, d, "elements", nil), what)})
	}
	works(t, d, "open_app", map[string]any{"app": fakephone.Settings}) // 1
	tap(`"Connections"`)                                               // 3
	works(t, d, "press", map[string]any{"key": "home"})                // 4
	p.Be(func() { p.Screen = "feed" })
	tap(`"Item 1"`) // 6

	// Opened there, and the last thing done in another app: a test stays in the one that was opened.
	steps(t, d, nil, `
A test of com.android.settings, 1 step:
 3  Tap Connections
Left out: 4, Home; 6, a tap in com.example.shop.
It checks nothing yet. Give save_test a text the screen should show.`)

	works(t, d, "open_app", map[string]any{"app": fakephone.Settings}) // 7
	tap(`"Connections"`)                                               // 9
	steps(t, d, nil, `
A test of com.android.settings, 1 step:
 9  Tap Connections
Step 3 came before the app was last opened. For a test of that one instead, give from 1 and to 6.
It checks nothing yet. Give save_test a text the screen should show.`)
	steps(t, d, map[string]any{"from": 1.0}, `
A test of com.android.settings, 2 steps:
 3  Tap Connections
 9  Tap Connections
Left out: 4, Home; 6, a tap in com.example.shop; 7, opening the app again.
It checks nothing yet.
Step 4 was a press of Home, and a test cannot do that. Step 6 was done in com.example.shop, and a test stays in one app. Step 7 was the app's second opening, and a test opens it once. The steps after that would start on a screen the test never reaches. Do it again without that, or end before it: give to 3.`)

	for _, c := range []struct {
		args map[string]any
		says string
	}{
		{map[string]any{"from": 0.0}, "There is no step 0: this session has steps 1 to 9."},
		{map[string]any{"to": 10.0}, "There is no step 10: this session has steps 1 to 9."},
		{map[string]any{"from": 5.0, "to": 2.0}, "from is 5 and to is 2, so there is nothing between them."},
	} {
		refuses(t, d, "test_steps", c.args, c.says)
	}
}

// ── WHAT IS NEVER IN IT ──────────────────────────────────────────────────────────────────────────────────────────────

// A text typed plainly, and only later as a secret, is one in the steps before too.
func TestNoStepHoldsASecret(t *testing.T) { inThePhonesTime(t, noStepHoldsASecret) }

func noStepHoldsASecret(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	look := func() string { return works(t, d, "elements", nil) }
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop})
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "Email"), "text": "correct horse"})
	steps(t, d, nil, "A test of com.example.shop, 1 step:\n 3  Type correct horse into the Email field\nIt checks nothing yet. Give save_test a text the screen should show.")
	works(t, d, "type", map[string]any{"id": idOf(t, look(), "password field"), "text": "correct horse"})
	steps(t, d, nil, `
A test of com.example.shop, 2 steps:
 3  Type a secret into the Email field
 5  Type a secret into the Password field
Steps 3 and 5 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`)
	for _, s := range d.test(0, 0).Steps {
		if strings.Contains(string(asJSON(t, s)), "correct") || !s.NeedsLogin || s.Value != "" {
			t.Errorf("%s", asJSON(t, s))
		}
	}
}

// What an AI tool would like a test to do is not what a test does: arguments test_steps has no use for are refused, and a step's words are
// made from what was touched.
func TestAnAIToolCannotWriteAStep(t *testing.T) { inThePhonesTime(t, anAIToolCannotWriteAStep) }

func anAIToolCannotWriteAStep(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop, "step": "PLANTED"})
	works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "Email"), "text": "ada", "step": "PLANTED"})
	works(t, d, "tap", map[string]any{"x": 1.0, "y": 1.0, "step": "PLANTED"})
	works(t, d, "press", map[string]any{"key": "back", "step": "PLANTED"})
	for _, args := range []map[string]any{{"steps": []any{"Tap PLANTED"}}, {"step": "PLANTED"}, {"selector": "PLANTED"}} {
		if a := call(t, d, "test_steps", args); !a.Failed || strings.Contains(words(a), "Tap PLANTED") {
			t.Errorf("%s: %s", asJSON(t, args), words(a))
		}
	}
	if got := works(t, d, "test_steps", nil); strings.Contains(got, "PLANTED") || strings.Contains(string(asJSON(t, d.test(0, 0))), "PLANTED") {
		t.Errorf("%s\n%s", got, asJSON(t, d.test(0, 0)))
	}
}

// ── WHERE IT GOES: NOWHERE ───────────────────────────────────────────────────────────────────────────────────────────

func TestAskingForTheStepsAsksNothingElse(t *testing.T) {
	inThePhonesTime(t, askingForTheStepsAsksNothingElse)
}

func askingForTheStepsAsksNothingElse(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop})
	works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "Email"), "text": "ada"})
	d.LetGo()
	asked := func(what string) { t.Errorf("test_steps asked %s", what) }
	theAndroid(d).Ask = func(context.Context, android.Question) ([]byte, error) { asked("adb"); return nil, nil }
	theAndroid(d).Probe = func(context.Context) inventory.Outcome { asked("which phones there are"); return inventory.Outcome{} }
	theAndroid(d).StillOffered = func(context.Context, string) (bool, error) { asked("whether the phone is there"); return true, nil }
	d.Hold = func(string) (func(), error) { asked("for the phone"); return func() {}, nil }
	for _, args := range []map[string]any{nil, {"from": 1.0}, {"to": 1.0}, {"from": 2.0, "to": 3.0}, {"from": 99.0}, {"from": 3.0, "to": 1.0}, {"from": "x"}, {"else": true}} {
		call(t, d, "test_steps", args)
	}
}

// NOTHING THAT SERVES AN AI TOOL CAN OPEN A CONNECTION ITSELF: none of these packages has the means. Only adb is run, by the program, and the
// test above says test_steps does not ask for it.
func TestWhatServesAnAIToolHasNoNetwork(t *testing.T) {
	for _, dir := range []string{".", "../mcp", "../teststeps", "../sessionlog", "../screen"} {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), dir+"/"+f.Name(), nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range parsed.Imports {
				path := strings.Trim(i.Path.Value, `"`)
				if path == "net" || strings.HasPrefix(path, "net/") || path == "os/exec" || path == "syscall" || strings.HasPrefix(path, "golang.org/x/net") {
					t.Errorf("%s/%s imports %s", dir, f.Name(), path)
				}
			}
		}
	}
}

// Which tools only look is said twice, here and in teststeps, which cannot ask this package.
func TestTheToolsThatLookAreTheSameInBothPlaces(t *testing.T) {
	for _, tool := range tools() {
		if tool.ofTouches || tool.name == "devices" { // neither is ever in the log
			continue
		}
		if teststeps.Looks(tool.name) != tool.looks {
			t.Errorf("%s: looks is %v here and %v in teststeps", tool.name, tool.looks, !tool.looks)
		}
	}
}

// ── THE TWO LOGS NTHCASE'S OWN TESTS ARE MADE FROM, in words ─────────────────────────────────────────────────────────

func TestWhatTheTwoKeptSessionsSay(t *testing.T) {
	for _, c := range []struct {
		log      string
		from, to int
		want     string
	}{
		{"shop", 0, 0, `
A test of com.example.shop, 7 steps:
  3  Tap the Sign in button
  5  Type ada@example.com into the Email field
  7  Type a secret into the Password field, then press Enter
 10  Tap the 3 s button
 12  Scroll down the list
 14  Tap the Oak Tray button
Left out: 9, a tap that did not work; 15, a tap that changed nothing.
Step 7 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`},
		{"settings", 0, 0, `
A test of com.android.settings, 1 step:
 8  Scroll down the list
Left out: 9 and 10, scrolls that changed nothing.
Steps 3 and 6 came before the app was last opened. For a test of those instead, give from 1 and to 6.
It checks nothing yet. Give save_test a text the screen should show.`},
		{"settings", 2, 6, `
A test of com.android.settings, 2 steps:
 3  Tap Connections
 6  Go back
It checks nothing yet. Give save_test a text the screen should show.`},
	} {
		log, err := os.ReadFile("../teststeps/testdata/" + c.log + ".jsonl")
		if err != nil {
			t.Fatal(err)
		}
		folder := t.TempDir()
		if err := os.WriteFile(filepath.Join(folder, "20261219T200000Z-00000000.jsonl"), log, 0o600); err != nil {
			t.Fatal(err)
		}
		read, err := sessionlog.Last(folder)
		if err != nil {
			t.Fatal(err)
		}
		d := &Desk{done: read.Entries}
		if got := testWords(d.test(c.from, c.to)); got != strings.TrimSpace(c.want) {
			t.Errorf("%s, %d to %d, says:\n%s\nwant\n%s", c.log, c.from, c.to, got, strings.TrimSpace(c.want))
		}
	}
}
