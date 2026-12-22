package simulator

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// ── A PANEL OF iOS'S OWN, IN THE APP'S WINDOW ────────────────────────────────────────────────────────────────────────
//
// After a sign-in iOS may ask whether to keep the password. It draws that panel inside the app's own window, so no other process gives it away. A
// person's AI tool tapped it away on a real iPhone, the tap was saved as a step, and the test could never pass: NthCase closes the panel itself
// before each step. The pages here are invented, and so is every word on them.

// holding is an element with others in it.
func holding(kind, more, inside string) string {
	return `<XCUIElementType` + kind + ` type="XCUIElementType` + kind + `" enabled="true" ` + more + `>` + inside + `</XCUIElementType` + kind + `>`
}

func button(words, place string) string {
	return one("Button", `name="`+words+`" label="`+words+`" traits="Button" `+place)
}

// over is a window over the app's page.
func over(inside string) string {
	const whole = `x="0" y="0" width="402" height="874"`
	return holding("Window", whole, holding("Other", whole, inside))
}

// panel is a sheet as iOS draws its own: the words in one scroll view, and the buttons in another below it.
func panel(title, buttons string) string {
	return over(holding("Sheet", `name="`+title+`" label="`+title+`" x="41" y="315" width="320" height="272"`,
		holding("ScrollView", `x="41" y="315" width="320" height="192"`, one("StaticText", `name="`+title+`" label="`+title+`" value="`+title+`" x="71" y="417" width="260" height="21"`))+
			holding("ScrollView", `x="41" y="507" width="320" height="80"`, holding("Other", `x="57" y="523" width="288" height="48"`, buttons))))
}

const (
	leading  = `x="57" y="523" width="140" height="48"`
	trailing = `x="205" y="523" width="140" height="48"`
)

// keepIt is the panel of the session below.
var keepIt = panel("Keep this sign-in?", button("Later", leading)+button("Keep", trailing))

// The invented shop: a page to sign in on, and a list of plants with a button in each row.
func gate(email, password, remember, focus string) string {
	has := func(field string) string { return fmt.Sprintf(`focused="%v" `, focus == field) }
	return page(shop, one("TextField", has("email")+`name="gate_email" label="" value="`+email+`" placeholderValue="Email" x="32" y="183" width="338" height="22"`)+
		one("SecureTextField", has("password")+`name="gate_password" label="" value="`+password+`" placeholderValue="Password" x="32" y="236" width="338" height="21"`)+
		one("Switch", `name="Remember me" label="Remember me" value="`+remember+`" traits="Button" x="32" y="280" width="338" height="31"`)+
		button("Go in", `x="16" y="324" width="370" height="52"`))
}

func plants(basket, more string, names ...string) string {
	rows := ""
	for i, name := range names {
		at := func(x, width int) string {
			return fmt.Sprintf(`x="%d" y="%d" width="%d" height="50"`, x, 200+i*60, width)
		}
		rows += holding("Cell", at(16, 370), one("StaticText", `name="`+name+`" label="`+name+`" value="`+name+`" `+at(32, 200))+button("Add", at(300, 70)))
	}
	return page(shop, one("StaticText", `name="basket" label="`+basket+`" value="`+basket+`" x="16" y="120" width="370" height="21"`)+
		holding("Table", `name="plant_list" label="" x="0" y="180" width="402" height="600"`, rows)+more)
}

// both runs test at a simulator and at a real iPhone. mac is the device the AI tool is at.
func both(t *testing.T, test func(t *testing.T, ai *talk, mac *aMac)) {
	timed(t, "a simulator", func(t *testing.T) {
		mac := newMac(t)
		test(t, at(t, mac), mac)
	})
	timed(t, "a real iPhone", func(t *testing.T) {
		p := adas(t)
		test(t, withPhones(t, p), p.aMac)
	})
}

// leads calls a tool that works, and gives what it says. next is the page it leads to, "" for the same.
func (t *talk) leads(mac *aMac, tool string, args map[string]any, next string) string {
	t.Helper()
	mac.mu.Lock()
	mac.next = next
	mac.mu.Unlock()
	said, failed := t.call(tool, args)
	if failed {
		t.Fatalf("%s %v: %s", tool, args, said)
	}
	return said
}

// taps looks, and taps the first element whose line holds what: two actions.
func (t *talk) taps(mac *aMac, what, next string) string {
	t.Helper()
	return t.leads(mac, "tap", map[string]any{"id": t.idOf(t.leads(mac, "elements", nil, ""), what, 1)}, next)
}

func TestATapOnIOSsOwnPanelIsNoStep(t *testing.T) {
	both(t, func(t *testing.T, ai *talk, mac *aMac) {
		saves := &savedHere{}
		ai.desk.Account = saves
		mac.opens = gate("Email", "Password", "0", "")
		field := func(what, text, next string, secret bool) {
			ai.leads(mac, "type", map[string]any{"id": ai.idOf(ai.leads(mac, "elements", nil, ""), what, 1), "text": text, "secret": secret}, next)
		}
		ai.leads(mac, "open_app", map[string]any{"app": shop}, "")                                                                         // 1
		field(`"Email"`, "ada@example.com", gate("ada@example.com", "Password", "0", "email"), false)                                      // 3
		field(`"Password"`, "a long secret", gate("ada@example.com", "•••••", "0", "password"), true)                                      // 5
		ai.taps(mac, `"Remember me"`, gate("ada@example.com", "•••••", "1", ""))                                                           // 7
		came := ai.taps(mac, `"Go in"`, plants("Nothing yet", keepIt, "Fern", "Moss", "Ivy"))                                              // 9
		shown := ai.leads(mac, "elements", nil, "")                                                                                        // 10
		went := ai.leads(mac, "tap", map[string]any{"id": ai.idOf(shown, `"Later"`, 1)}, plants("Nothing yet", "", "Fern", "Moss", "Ivy")) // 11
		after := ai.leads(mac, "elements", nil, "")                                                                                        // 12
		ai.leads(mac, "scroll", map[string]any{"direction": "down"}, plants("Nothing yet", "", "Ivy", "Reed", "Sage"))                     // 13
		ai.taps(mac, `"Add"`, plants("Added: Ivy", "", "Ivy", "Reed", "Sage"))                                                             // 15

		// THE AI TOOL IS TOLD that iOS asks, in the words of its other questions, and that its tap was the answer.
		const asks = "\niOS is asking the person something: \"Keep this sign-in?\"."
		if !strings.HasSuffix(came, asks) || !strings.Contains(shown, asks+"\n") {
			t.Errorf("the panel came: %s\nand is there: %s", came, shown)
		}
		if !strings.HasSuffix(went, "\nThat answered iOS's question. Go on: a test is not asked it, so test_steps leaves it out.") || strings.Contains(went+after, "is asking") {
			t.Errorf("the panel went: %s\nand after it: %s", went, after)
		}

		const six = `A test of com.example.shop-demo, 6 steps:
  3  Type ada@example.com into the Email field
  5  Type a secret into the Password field
  7  Tap the Remember me switch
  9  Tap the Go in button
 13  Scroll down the list
 15  Tap the Add button of Ivy
Left out: 11, a tap on a question of iOS's own, which a test is not asked.
Step 5 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`
		ai.is("test_steps", nil, six)

		// SAVED: the six and nothing of the panel, whole and up to that tap.
		save := func(args map[string]any) string {
			args["name"], args["secrets"] = "Add a plant", []any{map[string]any{"step": 5.0, "login": "Login.password"}}
			said, _ := ai.call("save_test", args)
			return said
		}
		save(map[string]any{})
		save(map[string]any{"to": 11.0})
		if len(saves.sent) != 2 || len(saves.sent[0].Steps) != 6 || len(saves.sent[1].Steps) != 4 {
			t.Fatalf("saved: %+v", saves.sent)
		}
		if sent, _ := json.Marshal(saves.sent); strings.Contains(string(sent), "Later") || strings.Contains(string(sent), "Keep") {
			t.Errorf("the panel is in the save: %s", sent)
		}
		// From that tap on, what came before it is missing; the tap itself never is.
		if said := save(map[string]any{"from": 11.0}); !strings.HasPrefix(said, "Steps 7 and 9 were left out by from.") || !strings.HasSuffix(said, "Give from 7.") {
			t.Errorf("from the tap on: %s", said)
		}
		if said := save(map[string]any{"checks": []any{map[string]any{"shows": "Fern", "after": 11.0}}}); !strings.HasPrefix(said, "Step 11 is not a step of this test, ") {
			t.Errorf("a check after the tap: %s", said)
		}
		if len(saves.sent) != 2 {
			t.Errorf("%d saves were sent", len(saves.sent))
		}
	})
}

// A range that is only the panel and what comes after it, or before it: the app opens with the panel up.
func TestARangeThatBeginsOrEndsAtThePanel(t *testing.T) {
	both(t, func(t *testing.T, ai *talk, mac *aMac) {
		saves := &savedHere{}
		ai.desk.Account = saves
		mac.opens = plants("Nothing yet", keepIt, "Fern")
		ai.leads(mac, "open_app", map[string]any{"app": shop}, "")   // 1
		ai.taps(mac, `"Later"`, plants("Nothing yet", "", "Fern"))   // 3
		ai.taps(mac, `"Add"`, plants("Added: Fern", keepIt, "Fern")) // 5
		ai.taps(mac, `"Keep"`, plants("Added: Fern", "", "Fern"))    // 7
		for _, c := range []map[string]any{{"from": 3.0}, {"to": 7.0}, {"from": 3.0, "to": 7.0}, {}} {
			c["name"] = "Add a fern"
			if said, failed := ai.call("save_test", c); failed {
				t.Errorf("%v: %s", c, said)
			}
			if sent := saves.sent[len(saves.sent)-1]; len(sent.Steps) != 1 || sent.Steps[0].Number != 5 {
				t.Errorf("%v sends %+v", c, sent.Steps)
			}
		}
		for _, c := range []map[string]any{{"to": 3.0}, {"from": 7.0, "to": 7.0}} {
			c["name"] = "Nothing"
			if said, failed := ai.call("save_test", c); !failed || !strings.HasPrefix(said, "There is nothing to save yet.\n") {
				t.Errorf("%v: %s", c, said)
			}
		}
	})
}

// THE PANEL IS TOLD BY ITS SHAPE, a sheet whose two buttons share a row, and by nothing else: not by its words, which are in the phone's
// language, nor by the side its first button is on. WHAT AN APP SHOWS IS ALWAYS A STEP.
func TestOnlyASheetWithTwoButtonsInARowIsIOSsOwn(t *testing.T) {
	const (
		upper = `x="8" y="700" width="386" height="57"`
		lower = `x="8" y="765" width="386" height="57"`
	)
	alert := func(inside string) string {
		return over(holding("Alert", `name="Empty the basket?" label="Empty the basket?" x="8" y="315" width="386" height="520"`, inside))
	}
	sheet := func(inside string) string {
		return over(holding("Sheet", `name="Remove Fern?" label="Remove Fern?" x="8" y="315" width="386" height="520"`, inside))
	}
	twice := func(words, place string) string { // as iOS 26 lists some buttons: one in the other
		return holding("Button", `name="`+words+`" label="`+words+`" `+place, button(words, place))
	}
	for name, c := range map[string]struct {
		shows, taps string
		step        bool
	}{
		"iOS's own":                     {keepIt, "Later", false},
		"its other button":              {keepIt, "Keep", false},
		"in other words":                {panel("Anmeldung merken?", button("Jetzt nicht", leading)+button("Merken", trailing)), "Jetzt nicht", false},
		"written from right to left":    {panel("هل تريد الحفظ؟", button("ليس الآن", trailing)+button("حفظ", leading)), "ليس الآن", false},
		"its buttons listed twice":      {panel("Keep it?", twice("Later", leading)+twice("Keep", trailing)), "Later", false},
		"over an app's alert":           {alert(button("Cancel", upper)+button("Empty", lower)) + keepIt, "Later", false},
		"an action sheet":               {sheet(button("Remove", upper) + button("Cancel", lower)), "Remove", true},
		"an action sheet with one":      {sheet(button("Remove", upper)), "Remove", true},
		"an action sheet with three":    {sheet(button("Up", leading) + button("Down", trailing) + button("Cancel", lower)), "Up", true},
		"an alert, side by side":        {alert(button("Cancel", leading) + button("Empty", trailing)), "Empty", true},
		"an alert, one under the other": {alert(button("Cancel", upper) + button("Empty", lower)), "Empty", true},
		"an app's alert over the panel": {keepIt + alert(button("Cancel", leading)+button("Empty", trailing)), "Empty", true},
		"two buttons of the app's":      {holding("Other", `x="41" y="507" width="320" height="80"`, button("Yes", leading)+button("No", trailing)), "Yes", true},
		"a panel that is off the screen": {strings.ReplaceAll(strings.ReplaceAll(keepIt, `x="41"`, `x="841"`), `x="0"`, `x="800"`) +
			holding("Other", `x="0" y="500" width="402" height="80"`, button("Yes", leading)), "Yes", true},
	} {
		timed(t, name, func(t *testing.T) {
			mac := newMac(t)
			ai := at(t, mac)
			mac.opens = plants("Nothing yet", c.shows, "Fern")
			opened := ai.leads(mac, "open_app", map[string]any{"app": shop}, "")
			said := ai.taps(mac, `"`+c.taps+`"`, plants("Nothing yet", "", "Fern"))
			if asks := strings.Contains(opened, "iOS is asking the person something"); asks == c.step {
				t.Errorf("it opened: %s", opened)
			}
			if answered := strings.Contains(said, "That answered iOS's question."); answered == c.step {
				t.Errorf("tapped: %s", said)
			}
			steps, _ := ai.call("test_steps", nil)
			if c.step != strings.Contains(steps, "\n 3  Tap the "+c.taps+" button") || c.step == strings.Contains(steps, "3, a tap on a question of iOS's own") {
				t.Errorf("test_steps says %s", steps)
			}
		})
	}
}

// Only a tap that ended the panel answered it.
func TestThePanelIsAnsweredOnlyWhenItWent(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai := at(t, mac)
		mac.opens = plants("Nothing yet", keepIt, "Fern")
		ai.leads(mac, "open_app", map[string]any{"app": shop}, "")
		if said := ai.leads(mac, "tap", map[string]any{"x": 230.0, "y": 420.0}, ""); strings.Contains(said, "answered") || !strings.HasSuffix(said, "iOS is asking the person something: \"Keep this sign-in?\".") {
			t.Errorf("a tap that did nothing: %s", said)
		}
		if said := ai.leads(mac, "press", map[string]any{"key": "home"}, ""); strings.Contains(said, "answered") {
			t.Errorf("home: %s", said)
		}
	})
}
