package simulator

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── A TEST SAVED FROM A SIMULATOR ────────────────────────────────────────────────────────────────────────────────────
//
// The design's recorded session (M3 design §8), screen by screen as the simulator gave them, played through the tools: open the shop, answer
// iOS's question for notifications, type an address, tap a field with no name, type a password as a secret, press enter, scroll twice, add a
// tray, go back, go home. Its screens are internal/screen/testdata/ios-shop.

// designPage is a screen of the recorded session; edits turn it into another one, as an act would have.
func designPage(t *testing.T, n string, edits ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "screen", "testdata", "ios-shop", "page-"+n+".xml"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(edits...).Replace(string(b))
}

// savedHere is where a test is saved to: it keeps what it was sent, and says what NthCase says once it took one.
type savedHere struct{ sent []teststeps.Save }

func (s *savedHere) SaveTest(_ context.Context, test teststeps.Save, _ string) (string, bool, bool) {
	s.sent = append(s.sent, test)
	return `Connected to Acme. Saved "Add a tray": 9 steps, 1 check. Open it to run it: https://nthcase.com/scenarios/1`, false, true
}

// idOf is the id elements gave the nth element whose line holds what, counted from 1.
func (t *talk) idOf(list, what string, nth int) string {
	t.Helper()
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, what) {
			if nth--; nth == 0 {
				return strings.Fields(line)[0]
			}
		}
	}
	t.Fatalf("no %q in\n%s", what, list)
	return ""
}

// recorded plays the session, and gives the AI tool and where it saves.
func recorded(t *testing.T) (*talk, *aMac, *savedHere) { return recordedSaying(t, nil) }

// recordedSaying plays the session with the AI tool's words for each call that touches, counted from 0: "" says none.
func recordedSaying(t *testing.T, says func(call int) string) (*talk, *aMac, *savedHere) {
	mac := newMac(t)
	signIn := designPage(t, "3")
	typedIn := designPage(t, "4", `name="signin_email" label=""`, `name="signin_email" label="" focused="true"`) // a tap gave it the focus
	password := designPage(t, "5")
	entered := strings.Replace(password, `name="signin_password" label=""`, `name="signin_password" label="" focused="true"`, 1)
	if entered == password {
		t.Fatal("the password field is not where it was")
	}
	list := designPage(t, "6")
	ai := at(t, mac)
	saves := &savedHere{}
	ai.desk.Account = saves
	mac.opens = designPage(t, "1")

	calls := 0
	step := func(tool string, args map[string]any, next string) {
		t.Helper()
		if says != nil && says(calls) != "" {
			args["step"] = says(calls)
		}
		calls++
		mac.mu.Lock()
		mac.next = next
		mac.mu.Unlock()
		said, failed := ai.call(tool, args)
		ai.heard = append(ai.heard, said)
		if failed {
			t.Fatalf("%s %v: %s", tool, args, said)
		}
	}
	elements := func() string { said, _ := ai.call("elements", nil); ai.heard = append(ai.heard, said); return said }

	step("open_app", map[string]any{"app": shop}, "")
	step("tap", map[string]any{"id": ai.idOf(elements(), `"Tell me when it ships"`, 1)}, designPage(t, "2"))
	step("tap", map[string]any{"id": ai.idOf(elements(), `"Allow"`, 1)}, signIn)
	step("type", map[string]any{"id": ai.idOf(elements(), `field "Email"`, 1), "text": "ayşe@example.com"}, typedIn)
	step("tap", map[string]any{"id": ai.idOf(elements(), `"Gift card code"`, 1)}, password)
	step("type", map[string]any{"id": ai.idOf(elements(), `"Password"`, 1), "text": "Tr0ub4dor&3-secret", "secret": true}, entered)
	step("press", map[string]any{"key": "enter"}, strings.ReplaceAll(list, `"Tray 1`, `"Tray 0`))
	ids := elements()
	step("scroll", map[string]any{"direction": "down", "id": ai.idOf(ids, `"#shop_list"`, 1)}, strings.ReplaceAll(list, `"Tray 1`, `"Tray 5`))
	step("scroll", map[string]any{"direction": "down", "id": ai.idOf(elements(), `"#shop_list"`, 1)}, list)
	step("tap", map[string]any{"id": ai.idOf(elements(), `"Add"`, 1)}, strings.ReplaceAll(list, `"Tray 1`, `"Tray 7`)) // Tray 11's is under the bar
	step("press", map[string]any{"key": "back"}, signIn)
	step("press", map[string]any{"key": "home"}, "")
	return ai, mac, saves
}

// password is what the session typed as a secret.
const password = "Tr0ub4dor&3-secret"

// AMENDED (M3 round 6c): the Add is found as Tray 12's, by the text of its row, and the two scrolls before it are one, until Tray 12 shows.
// WAS nine steps: two scrolls, then "Tap the Add button" at classchain=**/*[`name == "Add"`][2], the second "Add" of the screen, which on
// another screen, or after scrolls that stop elsewhere, is another tray's.
func TestTheRecordedSessionIsATestOfNineStepsInApplesForm(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		ai, _, _ := recorded(t)
		ai.is("test_steps", nil, `A test of com.example.shop-demo, 8 steps:
      3  Tap the Tell me when it ships button
      7  Type ayşe@example.com into the Email field
      9  Tap the Gift card code field
     11  Type a secret into the Password field
     12  Press Enter
 14, 16  Scroll down the list until Tray 12 shows
     18  Tap the Add button of Tray 12
     19  Go back
Left out: 5, a tap on a question of iOS's own, which a test is not asked; 20, Home.
Step 11 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`)

		// The design's nine, field by field, but for the words of going back, which are Android's own ("Go back"), and a secret that no login was
		// named for yet.
		b, err := os.ReadFile(filepath.Join("..", "..", "teststeps", "testdata", "shop-ios.steps.json"))
		if err != nil {
			t.Fatal(err)
		}
		var design struct{ Steps []teststeps.Step }
		if err := json.Unmarshal(b, &design); err != nil {
			t.Fatal(err)
		}
		design.Steps = byItsRow(t, design.Steps)
		got := teststeps.Of(ai.log, 0, 0)
		if len(got.Steps) != 8 || len(design.Steps) != 8 {
			t.Fatalf("%d steps, the design %d", len(got.Steps), len(design.Steps))
		}
		for i, g := range got.Steps {
			d := design.Steps[i]
			if d.Kind == "back" {
				d.Instruction = "Go back"
			}
			if d.NeedsLogin {
				d.Value = ""
			}
			g.Actions, g.Into = nil, ""
			d.Actions, d.Into = nil, ""
			gj, _ := json.Marshal(g)
			dj, _ := json.Marshal(d)
			if string(gj) != string(dj) {
				t.Errorf("step %d:\n%s\nthe design's\n%s", i+1, gj, dj)
			}
			for _, address := range []string{g.Selector, g.ScrollContainer} {
				if address != "" && !slices.ContainsFunc([]string{"accessibility-id=", "classchain=", "predicate=", "xpath=//*[@label="}, func(form string) bool { return strings.HasPrefix(address, form) }) {
					t.Errorf("step %d is addressed in Android's form: %s", i+1, address)
				}
			}
		}
	})
}

// byItsRow is the design's nine steps as this agent makes them since M3 round 6c: the Add of a tray found by the text of its row, and the scrolls
// before it one scroll until that text shows.
func byItsRow(t *testing.T, design []teststeps.Step) []teststeps.Step {
	t.Helper()
	if len(design) != 9 || design[5].Kind != "scroll" || design[6].Kind != "scroll" || design[7].Selector != "classchain=**/*[`name == \"Add\"`][2]" {
		t.Fatalf("the design's steps are not the nine they were: %+v", design)
	}
	until := design[5]
	until.Instruction, until.Selector = "Scroll down the list until Tray 12 shows", "accessibility-id=Tray 12"
	tap := design[7]
	tap.Instruction, tap.Selector = "Tap the Add button of Tray 12", `xpath=//*[@label="Tray 12"]/..//*[@name="Add"]`
	steps := append(append(slices.Clone(design[:5]), until, tap), design[8])
	for i := range steps {
		steps[i].Order = i + 1
	}
	return steps
}

// save_test sends what NthCase's save door takes of an iOS app: the platform "iOS", the bundle id as
// the simulator gave it, hyphen and all, and the steps in Apple's form. The secret is a saved login's name.
// AMENDED (M3 round 6c): 8 steps, the Add found by its row's text and scrolled to by it. WAS 9, with the Add at
// classchain=**/*[`name == "Add"`][2].
func TestASavedTestOfASimulatorIsAnIOSAppsTest(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		ai, _, saves := recorded(t)
		args := map[string]any{"name": "Add a tray", "checks": []any{map[string]any{"shows": "Added: Tray 12", "after": 18.0}},
			"secrets": []any{map[string]any{"step": 11.0, "login": "Login.password"}}}
		ai.is("save_test", args, `Connected to Acme. Saved "Add a tray": 9 steps, 1 check. Open it to run it: https://nthcase.com/scenarios/1
The build on this simulator stays on this Mac, and NthCase runs the test with one of its own. If the app in NthCase has none yet, upload the .app folder Xcode built, zipped, before you run it.`)
		// ONCE: a second save, of this test or another of the app, does not say it again.
		ai.is("save_test", args, `Connected to Acme. Saved "Add a tray": 9 steps, 1 check. Open it to run it: https://nthcase.com/scenarios/1`)
		args["name"] = "Add a tray, again"
		ai.is("save_test", args, `Connected to Acme. Saved "Add a tray": 9 steps, 1 check. Open it to run it: https://nthcase.com/scenarios/1`)

		sent := saves.sent[0]
		if sent.Platform != "iOS" || sent.PackageID != "com.example.shop-demo" || sent.AppID != "" || len(sent.Steps) != 8 {
			t.Fatalf("sent %+v", sent)
		}
		body, _ := json.Marshal(sent)
		for _, want := range []string{`"packageId":"com.example.shop-demo"`, `"platform":"iOS"`,
			`"selector":"classchain=**/XCUIElementTypeTextField[` + "`" + `placeholderValue == \"Gift card code\"` + "`" + `]"`,
			`"scrollContainer":"accessibility-id=shop_list"`, `"selector":"accessibility-id=Tray 12"`,
			`"instruction":"Scroll down the list until Tray 12 shows"`, `"selector":"xpath=//*[@label=\"Tray 12\"]/..//*[@name=\"Add\"]"`,
			`"instruction":"Tap the Add button of Tray 12"`,
			`"value":"{{secret:Login.password}}"`, `"instruction":"Type a saved login into the Password field"`} {
			if !strings.Contains(string(body), want) {
				t.Errorf("the save holds no %s:\n%s", want, body)
			}
		}
		for _, android := range []string{"Android", "resource-id=", "text=", "uiautomator="} {
			if strings.Contains(string(body), android) {
				t.Errorf("the save of an iOS app says %s:\n%s", android, body)
			}
		}
	})
}

// A SECRET IS A SAVED LOGIN'S NAME, never the text: not in an answer, a record of the session, or what is sent.
func TestTheSecretIsNowhere(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		ai, _, saves := recorded(t)
		said, _ := ai.call("test_steps", nil)
		ai.heard = append(ai.heard, said)
		said, _ = ai.call("save_test", map[string]any{"name": "Add a tray", "secrets": []any{map[string]any{"step": 11.0, "login": "Login.password"}}})
		ai.heard = append(ai.heard, said)
		kept, _ := json.Marshal(ai.log)
		sent, _ := json.Marshal(saves.sent)
		for where, words := range map[string]string{"an answer": strings.Join(ai.heard, "\n"), "the session's record": string(kept), "the save": string(sent)} {
			if strings.Contains(words, password) || strings.Contains(words, "Tr0ub4dor") {
				t.Errorf("the secret is in %s", where)
			}
		}
		if !strings.Contains(string(sent), `{{secret:Login.password}}`) {
			t.Errorf("the save names no login: %s", sent)
		}
	})
}

// WHAT A TEST CANNOT DO IS NOT SAVED on iOS either: home, recents, another app, a back where no bar has a back button, an enter where no field has
// the focus. The last three are refused, so nothing was done; home and the other app are left out.
func TestWhatIsNotSavedOnASimulator(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		saves := &savedHere{}
		ai.desk.Account = saves
		mac.opens = designPage(t, "3") // the sign-in page: no back button, and no field has the focus
		do := func(tool string, args map[string]any, next string, fails bool) {
			t.Helper()
			mac.mu.Lock()
			mac.next = next
			mac.mu.Unlock()
			if said, failed := ai.call(tool, args); failed != fails {
				t.Fatalf("%s %v: failed=%v %s", tool, args, failed, said)
			}
		}
		elements := func() string { said, _ := ai.call("elements", nil); return said }
		do("open_app", map[string]any{"app": shop}, "", false)
		do("press", map[string]any{"key": "back"}, "", true)
		do("press", map[string]any{"key": "enter"}, "", true)
		do("press", map[string]any{"key": "recents"}, "", true)
		// The tap brings another app to the front, as a link that opens one does; what is done there is another app's.
		notesPage := page(notes, one("Button", `name="New" label="New" x="0" y="100" width="100" height="40"`))
		do("tap", map[string]any{"id": ai.idOf(elements(), `"Tell me when it ships"`, 1)}, notesPage, false)
		do("tap", map[string]any{"id": ai.idOf(elements(), `"New"`, 1)}, page(notes, one("Button", `name="Done" label="Done" x="0" y="100" width="100" height="40"`)), false)
		do("press", map[string]any{"key": "home"}, "", false)

		ai.is("test_steps", nil, `A test of com.example.shop-demo, 1 step:
 6  Tap the Tell me when it ships button
Left out: 2, 3 and 4, key presses that did not work; 8, a tap in com.example.notes; 9, Home.
It checks nothing yet. Give save_test a text the screen should show.`)
		ai.is("save_test", map[string]any{"name": "Ask to be told"}, `Connected to Acme. Saved "Add a tray": 9 steps, 1 check. Open it to run it: https://nthcase.com/scenarios/1
The build on this simulator stays on this Mac, and NthCase runs the test with one of its own. If the app in NthCase has none yet, upload the .app folder Xcode built, zipped, before you run it.`)
		if sent := saves.sent[0]; len(sent.Steps) != 1 || sent.Steps[0].Kind != "tap" || sent.Platform != "iOS" {
			t.Errorf("sent %+v", sent)
		}
	})
}

// AN AI TOOL THAT SAYS THE AGENT'S OWN SENTENCES, word for word, has the same test as one that says nothing, or other words: the Gift card code
// field and back above all, which the live pass lost. Where the agent took the AI tool's words, its log says so.
// AMENDED (M3 round 6c): the Add is Tray 12's and the scrolls are one, as in TestTheRecordedSessionIsATestOfNineStepsInApplesForm.
func TestTheWordsAreTheSameWhateverTheAIToolSays(t *testing.T) {
	const want = `A test of com.example.shop-demo, 8 steps:
      3  Tap the Tell me when it ships button
      7  Type ayşe@example.com into the Email field
      9  Tap the Gift card code field
     11  Type a secret into the Password field
     12  Press Enter
 14, 16  Scroll down the list until Tray 12 shows
     18  Tap the Add button of Tray 12
     19  Go back
Left out: 5, a tap on a question of iOS's own, which a test is not asked; 20, Home.
Step 11 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`
	var own []string
	timed(t, "", func(t *testing.T) {
		ai, _, _ := recorded(t)
		for _, e := range ai.log {
			if e.Step != nil {
				own = append(own, e.Step.Instruction)
			}
		}
	})
	if len(own) != 12 || own[4] != "Tap the Gift card code field" || own[10] != "Go back" {
		t.Fatalf("the agent's own sentences: %q", own)
	}
	for name, says := range map[string]func(int) string{
		"the agent's own":   func(call int) string { return own[call] },
		"other words":       func(int) string { return "do what comes next" },
		"the agent's, then": func(call int) string { return own[call] + " then" },
	} {
		timed(t, "", func(t *testing.T) {
			ai, _, _ := recordedSaying(t, says)
			ai.is("test_steps", nil, want)
			var taken []int
			for i, e := range ai.log {
				if e.Step != nil && e.Step.SaidTaken {
					taken = append(taken, i+1)
				}
			}
			if fmt.Sprint(taken) != "[14 16]" { // the scrolls: the list has no name but its identifier
				t.Errorf("%s: the log says the AI tool's words were taken for %v", name, taken)
			}
		})
	}
}
