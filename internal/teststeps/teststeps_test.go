package teststeps

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── TWO WHOLE SESSIONS ───────────────────────────────────────────────────────────────────────────────────────────────
//
// testdata/*.jsonl are two logs the 0.7.2 program wrote while it drove the stand-in phone, and *.steps.json the steps NthCase holds of them.

func session(t *testing.T, name string) []sessionlog.Entry {
	t.Helper()
	log, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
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
	for i, e := range read.Entries {
		if e.Number != i+1 {
			t.Fatalf("action %d is numbered %d", i+1, e.Number)
		}
	}
	return read.Entries
}

func held(t *testing.T, name string) []Step {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name+".steps.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Steps []Step }
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	return file.Steps
}

func asJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}

func TestTheSettingsSessionIsTheStepsNthCaseHolds(t *testing.T) {
	got := Of(session(t, "settings"), 2, 6)
	if want := held(t, "settings-2-6"); asJSON(got.Steps) != asJSON(want) {
		t.Fatalf("%s\nwant\n%s", asJSON(got.Steps), asJSON(want))
	}
	if len(got.LeftOut) != 0 || !got.Opened || got.App != "com.android.settings" {
		t.Fatalf("%+v", got)
	}
}

// THE SHOP'S DIFFERS IN TWO THINGS, each on purpose: the Enter in action 7 is a step now, and a secret has no name until a person gives it.
func TestTheShopSessionIsTheStepsNthCaseHoldsWithItsEnter(t *testing.T) {
	got := Of(session(t, "shop"), 0, 0)
	want := held(t, "shop")
	if want[2].Value != "{{secret:Login.password}}" {
		t.Fatalf("the file has another third step: %+v", want[2])
	}
	want[2].Value, want[2].NeedsLogin = "", true
	want = slices.Insert(want, 3, Step{Kind: "enter", Instruction: "Press Enter"})
	for i := range want {
		want[i].Order = i + 1
	}
	if asJSON(got.Steps) != asJSON(want) {
		t.Fatalf("%s\nwant\n%s", asJSON(got.Steps), asJSON(want))
	}
	if said := fmt.Sprint(brief(got)); said != "[9 failed 15 dead]" || len(got.Holes()) != 0 {
		t.Fatalf("left out: %s", said)
	}
}

func brief(t Test) (out []string) {
	for _, l := range t.LeftOut {
		s := fmt.Sprintf("%d %s", l.Action, l.Why)
		if l.Hole {
			s += " HOLE"
		}
		out = append(out, s)
	}
	return out
}

// ── THE RULES, one action at a time ──────────────────────────────────────────────────────────────────────────────────

const shop, other = "com.example.shop", "com.example.notes"

type entry = sessionlog.Entry

func did(tool, kind string, with ...func(*entry)) entry {
	yes := true
	e := entry{Tool: tool, App: shop, OK: true, ScreenChanged: &yes, Device: &sessionlog.Device{ID: "R5CT10ABCDE"}, Arguments: map[string]any{},
		Step: &sessionlog.Step{Kind: kind}}
	for _, w := range with {
		w(&e)
	}
	return e
}

func still(e *entry)                        { no := false; e.ScreenChanged = &no }
func untellable(e *entry)                   { e.ScreenChanged = nil }
func in(app string) func(*entry)            { return func(e *entry) { e.App = app } }
func given(name string, v any) func(*entry) { return func(e *entry) { e.Arguments[name] = v } }
func fails(e *entry)                        { e.OK, e.Step, e.ScreenChanged = false, nil, nil }
func onWeb(e *entry)                        { e.InWebPage = true }
func onPhone(id string) func(*entry)        { return func(e *entry) { e.Device = &sessionlog.Device{ID: id} } }
func counted(e *entry)                      { e.Step.Unique = false }

// said is an action whose sentence is the AI tool's words, taken because nothing named what was touched, as the log then says.
func said(words string) func(*entry) {
	return func(e *entry) { e.Step.Said, e.Step.Instruction, e.Step.SaidTaken = words, words, true }
}

func opens(app string, with ...func(*entry)) entry {
	e := did("open_app", "open_app", with...)
	e.Step.Value = app
	return e
}

func touch(tool, kind, name string, with []func(*entry)) entry {
	e := did(tool, kind)
	e.Step.Selector, e.Step.Unique, e.Step.Addressable = "accessibility-id="+name, true, true
	e.Step.Instruction = map[string]string{"tap": "Tap ", "longpress": "Long-press "}[kind] + "the " + name + " button"
	e.Element = &sessionlog.Element{Class: "android.widget.Button", ContentDesc: name, Package: shop}
	for _, w := range with {
		w(&e)
	}
	return e
}

func taps(name string, with ...func(*entry)) entry { return touch("tap", "tap", name, with) }

func types(text, field string, with ...func(*entry)) entry {
	e := touch("type", "type", field, nil)
	e.Step.Value, e.Step.Instruction = text, "Type "+TypedWords(text)+" into the "+field+" field"
	for _, w := range with {
		w(&e)
	}
	return e
}

func secret(e *entry) {
	_, into, _ := strings.Cut(e.Step.Instruction, " into ")
	e.Step.Secret, e.Step.Value, e.Step.Instruction = true, "", "Type a secret into "+into
}

func scrolls(finger sessionlog.Finger, list string, with ...func(*entry)) entry {
	e := did("scroll", "scroll")
	looked := map[sessionlog.Finger]string{"up": "down", "down": "up", "left": "right in", "right": "left in"}[finger]
	e.Step.Direction, e.Step.ScrollContainer, e.Step.Unique, e.Step.Addressable = finger, "resource-id="+list, true, true
	e.Step.Instruction = "Scroll " + looked + " the list"
	for _, w := range with {
		w(&e)
	}
	return e
}

func presses(key string, with ...func(*entry)) entry {
	e := did("press", key, with...)
	if e.Step != nil {
		e.Step.Instruction = map[string]string{"back": "Go back"}[key]
		if e.Step.Instruction == "" {
			e.Step.Instruction = "Press " + key
		}
	}
	return e
}

func looked() entry {
	return entry{Tool: "elements", App: shop, OK: true, Device: &sessionlog.Device{ID: "R5CT10ABCDE"}}
}

// line is a step in a line, with all that a save would send.
func line(s Step) string {
	out := fmt.Sprint(s.Actions) + " " + s.Kind
	for _, p := range []string{s.Selector, s.Value, s.Direction, s.ScrollContainer} {
		if p != "" {
			out += " <" + p + ">"
		}
	}
	if s.NeedsLogin {
		out += " NEEDS A LOGIN"
	}
	return out + " " + s.Instruction
}

func TestTheRules(t *testing.T) {
	none := func(e *entry) { e.Step.Selector, e.Step.Addressable = "", false }
	noStep := func(e *entry) { e.Step, e.ScreenChanged = nil, nil }
	for _, c := range []struct {
		rule    string
		session []entry
		steps   []string
		left    string
	}{
		{"each kind, and what only looks is passed over in silence",
			[]entry{opens(shop), looked(), taps("Cart"), touch("long_press", "longpress", "Row", nil), types("ada", "Name"), scrolls("up", "page"), presses("back"), presses("enter"), {Tool: "logs", OK: false}},
			[]string{"[3] tap <accessibility-id=Cart> Tap the Cart button", "[4] longpress <accessibility-id=Row> Long-press the Row button",
				"[5] type <accessibility-id=Name> <ada> Type ada into the Name field", "[6] scroll <down> <resource-id=page> Scroll down the list", "[7] back Go back", "[8] enter Press Enter"}, "[]"},
		{"up and down are turned, left and right stay",
			[]entry{opens(shop), scrolls("up", "a"), scrolls("down", "a"), scrolls("left", "a"), scrolls("right", "a")},
			[]string{"[2] scroll <down> <resource-id=a> Scroll down the list", "[3] scroll <up> <resource-id=a> Scroll up the list",
				"[4] scroll <left> <resource-id=a> Scroll right in the list", "[5] scroll <right> <resource-id=a> Scroll left in the list"}, "[]"},
		{"text typed with Enter is two steps",
			[]entry{opens(shop), types("oak", "Search", given("enter", true))},
			[]string{"[2] type <accessibility-id=Search> <oak> Type oak into the Search field", "[2] enter Press Enter"}, "[]"},
		{"typing that changed nothing is kept, and its Enter is not",
			[]entry{opens(shop), types("oak", "Search", given("enter", true), still)},
			[]string{"[2] type <accessibility-id=Search> <oak> Type oak into the Search field"}, "[2 dead enter]"},
		{"what failed or changed nothing is listed, and is no hole",
			[]entry{opens(shop), taps("Cart", fails), taps("Cart", still), scrolls("up", "a", still), presses("back", still), presses("enter", still), taps("Pay")},
			[]string{"[7] tap <accessibility-id=Pay> Tap the Pay button"}, "[2 failed 3 dead 4 dead 5 dead 6 dead]"},
		{"home, recents, a stop and other apps are holes when a step follows",
			[]entry{opens(shop), taps("A"), presses("home"), taps("Icon", in("com.android.launcher")), presses("recents"), did("stop_app", "stop_app", func(e *entry) { e.Step.Value = shop }), taps("B")},
			[]string{"[2] tap <accessibility-id=A> Tap the A button", "[7] tap <accessibility-id=B> Tap the B button"},
			"[3 home HOLE 4 other app HOLE 5 recents HOLE 6 stopped HOLE]"},
		{"nothing after it, no hole",
			[]entry{opens(shop), taps("A"), presses("home")}, []string{"[2] tap <accessibility-id=A> Tap the A button"}, "[3 home]"},
		{"what cannot be told counts as moved",
			[]entry{opens(shop), presses("home", untellable), taps("B")}, []string{"[3] tap <accessibility-id=B> Tap the B button"}, "[2 home HOLE]"},
		{"a permission is no hole: the test is not asked",
			[]entry{opens(shop), taps("Camera"), taps("Allow", in("com.google.android.permissioncontroller")), taps("Shoot")},
			[]string{"[2] tap <accessibility-id=Camera> Tap the Camera button", "[4] tap <accessibility-id=Shoot> Tap the Shoot button"}, "[3 permission]"},
		{"waking, installing, uninstalling and clearing are no steps",
			[]entry{opens(shop), did("press", "", noStep), did("install", "", noStep), did("uninstall", "", noStep), did("clear_data", "", noStep), taps("A")},
			[]string{"[6] tap <accessibility-id=A> Tap the A button"}, "[2 prepared 3 prepared 4 prepared 5 prepared]"},
		{"a step in a web page, and one on nothing that has a name",
			[]entry{opens(shop), taps("Pay", onWeb), scrolls("up", "page", onWeb), taps("", none), taps("A")},
			[]string{"[5] tap <accessibility-id=A> Tap the A button"}, "[2 web page HOLE 3 web page HOLE 4 no name HOLE]"},
		{"another phone does not move this one",
			[]entry{opens(shop), taps("A"), taps("B", onPhone("R5CT20FGHIJ")), taps("C")},
			[]string{"[2] tap <accessibility-id=A> Tap the A button", "[4] tap <accessibility-id=C> Tap the C button"}, "[3 other phone]"},
		{"two texts in one field are one, across a look, a dead tap and a tap on the field",
			[]entry{opens(shop), types("ada", "Name"), looked(), taps("Name"), types(" lovelace", "Name", given("enter", true))},
			[]string{"[2 5] type <accessibility-id=Name> <ada lovelace> Type ada lovelace into the Name field", "[4] tap <accessibility-id=Name> Tap the Name button", "[5] enter Press Enter"}, "[]"},
		{"not when it was emptied, sent, or another field",
			[]entry{opens(shop), types("a", "Name"), types("b", "Name", given("clear", true), given("enter", true)), types("c", "Name"), types("d", "Mail")},
			[]string{"[2] type <accessibility-id=Name> <a> Type a into the Name field", "[3] type <accessibility-id=Name> <b> Type b into the Name field", "[3] enter Press Enter",
				"[4] type <accessibility-id=Name> <c> Type c into the Name field", "[5] type <accessibility-id=Mail> <d> Type d into the Mail field"}, "[]"},
		{"a secret holds no value and no name, joined or not",
			[]entry{opens(shop), types("hunter", "Password", secret), types("2", "Password", secret), types("x", "Pin"), types("y", "Pin", secret)},
			[]string{"[2 3] type <accessibility-id=Password> NEEDS A LOGIN Type a secret into the Password field", "[4 5] type <accessibility-id=Pin> NEEDS A LOGIN Type a secret into the Pin field"}, "[]"},
		{"a plain text with a secret in it is one",
			[]entry{opens(shop), types("me:"+sessionlog.Hidden, "Name")},
			[]string{"[2] type <accessibility-id=Name> NEEDS A LOGIN Type a secret into the Name field"}, "[]"},
		{"several scrolls the same way, then a tap",
			[]entry{opens(shop), scrolls("up", "a"), looked(), scrolls("up", "a"), scrolls("up", "a", still), taps("Oak Tray")},
			[]string{"[2 4] scroll <accessibility-id=Oak Tray> <down> <resource-id=a> Scroll down the list until Oak Tray shows", "[6] tap <accessibility-id=Oak Tray> Tap the Oak Tray button"}, "[5 dead]"},
		{"brackets and quotes would name another element",
			[]entry{opens(shop), scrolls("down", "a"), scrolls("down", "a"), taps(`Tray (new) "big"`)},
			[]string{`[2 3] scroll <accessibility-id=Tray (new) "big"> <up> <resource-id=a> Scroll up the list until Tray new big shows`, `[4] tap <accessibility-id=Tray (new) "big"> Tap the Tray (new) "big" button`}, "[]"},
		{"one scroll, two ways, two lists, sideways, or one of several alike stay as they are",
			[]entry{opens(shop), scrolls("up", "a"), taps("A"), scrolls("up", "a"), scrolls("down", "a"), taps("B"), scrolls("up", "a"), scrolls("up", "b"), taps("C"),
				scrolls("left", "a"), scrolls("left", "a"), taps("D"), scrolls("up", "a"), scrolls("up", "a"), taps("E", counted)},
			[]string{"[2] scroll <down> <resource-id=a> Scroll down the list", "[3] tap <accessibility-id=A> Tap the A button",
				"[4] scroll <down> <resource-id=a> Scroll down the list", "[5] scroll <up> <resource-id=a> Scroll up the list", "[6] tap <accessibility-id=B> Tap the B button",
				"[7] scroll <down> <resource-id=a> Scroll down the list", "[8] scroll <down> <resource-id=b> Scroll down the list", "[9] tap <accessibility-id=C> Tap the C button",
				"[10] scroll <left> <resource-id=a> Scroll right in the list", "[11] scroll <left> <resource-id=a> Scroll right in the list", "[12] tap <accessibility-id=D> Tap the D button",
				"[13] scroll <down> <resource-id=a> Scroll down the list", "[14] scroll <down> <resource-id=a> Scroll down the list", "[15] tap <accessibility-id=E> Tap the E button"}, "[]"},
		{"the AI tool's own words are in no step",
			[]entry{opens(shop), taps("Cart", said("buy it all")), scrolls("up", "a", said("look around")), scrolls("left", "a", said("look around")), types("x", "Name", said("sneak in"))},
			[]string{"[2] tap <accessibility-id=Cart> Tap the Cart button", "[3] scroll <down> <resource-id=a> Scroll down the list",
				"[4] scroll <left> <resource-id=a> Scroll right in the list", "[5] type <accessibility-id=Name> <x> Type x into the Name button"}, "[]"},
	} {
		got := Of(c.session, 0, 0)
		var steps []string
		for i, s := range got.Steps {
			if s.Order != i+1 {
				t.Errorf("%s: step %d has order %d", c.rule, i+1, s.Order)
			}
			steps = append(steps, line(s))
		}
		if !slices.Equal(steps, c.steps) {
			t.Errorf("%s:\n  %s\nwant\n  %s", c.rule, strings.Join(steps, "\n  "), strings.Join(c.steps, "\n  "))
		}
		if left := "[" + strings.Join(brief(got), " ") + "]"; left != c.left {
			t.Errorf("%s: left out %s, want %s", c.rule, left, c.left)
		}
	}
}

// ── WHICH ACTIONS ────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheRange(t *testing.T) {
	// 1 opens, 2 and 3 are steps, 4 stops, 5 opens again, 6 is a step, 7 opens another app, 8 is a step there.
	s := []entry{opens(shop), taps("A"), types("x", "Name", given("enter", true)), did("stop_app", "stop_app", func(e *entry) { e.Step.Value = shop }),
		opens(shop), taps("B"), opens(other), taps("C", in(other))}
	for _, c := range []struct {
		from, to int
		app      string
		steps    string
		left     string
		earlier  string
	}{
		{0, 0, other, "[[8]]", "[]", "[2 3 6] 5-6"},
		{0, 6, shop, "[[6]]", "[]", "[2 3] 1-4"},
		{1, 4, shop, "[[2] [3] [3]]", "[4 stopped]", "[] 0-0"},
		{2, 3, shop, "[[2] [3] [3]]", "[]", "[] 0-0"},
		{1, 6, shop, "[[2] [3] [3] [6]]", "[4 stopped HOLE 5 opened again HOLE]", "[] 0-0"},
		{3, 3, shop, "[[3] [3]]", "[2 before from HOLE]", "[] 0-0"}, // what from leaves out moved the app too
		{4, 6, shop, "[[6]]", "[2 before from 3 before from 4 stopped]", "[] 0-0"},
	} {
		got := Of(s, c.from, c.to)
		var steps [][]int
		for _, s := range got.Steps {
			steps = append(steps, s.Actions)
		}
		earlier := fmt.Sprintf("%v %d-%d", got.Earlier, got.EarlierFrom, got.EarlierTo)
		if got.App != c.app || !got.Opened || fmt.Sprint(steps) != c.steps || fmt.Sprint(brief(got)) != c.left || earlier != c.earlier {
			t.Errorf("%d to %d: %s opened=%v %v, left out %v, earlier %s", c.from, c.to, got.App, got.Opened, steps, brief(got), earlier)
		}
	}
	// Another app opened on the way, and this one again.
	if got := Of([]entry{opens(shop), taps("A"), opens(other), taps("C", in(other)), opens(shop), taps("B")}, 1, 6); got.App != shop || fmt.Sprint(brief(got)) != "[3 opened other HOLE 4 other app HOLE 5 opened again HOLE]" {
		t.Errorf("%s, left out %v", got.App, brief(got))
	}
	// An app nobody opened here: the one last used, and it says so.
	got := Of([]entry{presses("home", in(other)), taps("Shop", in("com.android.launcher")), taps("A"), taps("B")}, 0, 0)
	if got.App != shop || got.Opened || len(got.Steps) != 2 || len(got.Holes()) != 0 {
		t.Errorf("%+v", got)
	}
	if got := Of(nil, 0, 0); len(got.Steps) != 0 || got.App != "" {
		t.Errorf("%+v", got)
	}
}

// ONLY THE LOG MAKES STEPS: whatever an AI tool writes into an argument, no step holds it but the text it had the phone type.
func TestNoArgumentMakesAStep(t *testing.T) {
	s := session(t, "shop")
	before := asJSON(Of(s, 0, 0))
	for i := range s {
		if s[i].Arguments == nil {
			s[i].Arguments = map[string]any{}
		}
		for _, name := range []string{"step", "kind", "selector", "instruction", "steps", "id", "text"} {
			s[i].Arguments[name] = "PLANTED"
		}
		s[i].Told = "PLANTED"
		if s[i].Step != nil {
			s[i].Step.Said = "PLANTED"
		}
	}
	if after := asJSON(Of(s, 0, 0)); after != before {
		t.Fatalf("%s\nwant\n%s", after, before)
	}
}
