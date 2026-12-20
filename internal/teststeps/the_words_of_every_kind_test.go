package teststeps

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── THE WORDS OF A STEP, OF EVERY KIND, ON BOTH PLATFORMS ────────────────────────────────────────────────────────────
//
// Each kind of step the session log can hold, with the agent's own sentence for it. Each is told three ways: the AI tool said that very
// sentence; it said other words; the agent had nothing to name what was touched and took the AI tool's words, which the log says. THE STEP'S
// SENTENCE IS THE AGENT'S ALL THREE TIMES.

const shopIOS = "com.example.shop-demo"

// kindCase is one action: its kind, what it was on, and the agent's own sentence for it.
type kindCase struct {
	platform, kind, selector, class, id, value string
	secret                                     bool
	finger                                     sessionlog.Finger
	own                                        string
}

func (c kindCase) entry(said, instruction string, taken bool) entry {
	e := did(map[string]string{"longpress": "long_press", "back": "press", "enter": "press", "home": "press", "recents": "press"}[c.kind], c.kind)
	if e.Tool == "" {
		e.Tool = c.kind
	}
	e.Device.Platform = c.platform
	e.Point = &sessionlog.Point{X: 40, Y: 90}
	if c.class != "" {
		e.Element = &sessionlog.Element{Class: c.class, ResourceID: c.id, Password: c.secret}
	}
	s := e.Step
	s.Selector, s.Unique, s.Addressable = c.selector, true, c.selector != ""
	s.Value, s.Secret, s.Direction = c.value, c.secret, c.finger
	if c.kind == "scroll" {
		s.ScrollContainer, s.Selector = c.selector, ""
	}
	s.Instruction, s.Said, s.SaidTaken = instruction, said, taken
	return e
}

var everyKind = []kindCase{
	// Android
	{platform: "Android", kind: "tap", selector: "accessibility-id=Cart", class: "android.widget.Button", own: "Tap the Cart button"},
	{platform: "Android", kind: "tap", selector: "text=Connections", class: "android.widget.LinearLayout", own: "Tap Connections"},
	{platform: "Android", kind: "tap", selector: "resource-id=com.example.shop:id/search_plate", class: "android.view.View", id: "com.example.shop:id/search_plate", own: "Tap the search plate"},
	{platform: "Android", kind: "tap", selector: "resource-id=com.example.shop:id/b7", class: "android.widget.Button", id: "com.example.shop:id/b7", own: "Tap the button"},
	{platform: "Android", kind: "longpress", selector: "accessibility-id=Row", class: "android.widget.Button", own: "Long-press the Row button"},
	{platform: "Android", kind: "type", selector: "accessibility-id=Name", class: "android.widget.EditText", value: "ada", own: "Type ada into the Name field"},
	{platform: "Android", kind: "type", selector: "accessibility-id=Password", class: "android.widget.EditText", secret: true, own: "Type a secret into the Password field"},
	{platform: "Android", kind: "scroll", selector: "resource-id=a", finger: "up", own: "Scroll down the list"},
	{platform: "Android", kind: "scroll", selector: "resource-id=a", finger: "down", own: "Scroll up the list"},
	{platform: "Android", kind: "scroll", selector: "resource-id=a", finger: "left", own: "Scroll right in the list"},
	{platform: "Android", kind: "scroll", selector: "resource-id=a", finger: "right", own: "Scroll left in the list"},
	{platform: "Android", kind: "back", own: "Go back"},
	{platform: "Android", kind: "enter", own: "Press Enter"},
	{platform: "Android", kind: "home", own: "Press home"},
	{platform: "Android", kind: "recents", own: "Press recents"},
	{platform: "Android", kind: "open_app", value: shop, own: "Open " + shop},
	{platform: "Android", kind: "stop_app", value: shop, own: "Stop " + shop},
	// iOS
	{platform: "iOS", kind: "tap", selector: "accessibility-id=Tell me when it ships", class: "XCUIElementTypeButton", own: "Tap the Tell me when it ships button"},
	{platform: "iOS", kind: "tap", selector: "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`]", class: "XCUIElementTypeTextField", own: "Tap the Gift card code field"},
	{platform: "iOS", kind: "tap", selector: "classchain=**/XCUIElementTypeStaticText[`label == \"Welcome\"`]", class: "XCUIElementTypeStaticText", own: "Tap Welcome"},
	{platform: "iOS", kind: "tap", selector: "classchain=**/*[`name == \"Add\"`][3]", class: "XCUIElementTypeButton", own: "Tap the Add button"},
	{platform: "iOS", kind: "tap", selector: "classchain=**/XCUIElementTypeTextField[2]", class: "XCUIElementTypeTextField", own: "Tap the field"},
	{platform: "iOS", kind: "longpress", selector: "classchain=**/XCUIElementTypeCell[`label == \"Tray 12\"`]", class: "XCUIElementTypeCell", own: "Long-press Tray 12"},
	{platform: "iOS", kind: "type", selector: "classchain=**/XCUIElementTypeTextField[`placeholderValue == \"Gift card code\"`]", class: "XCUIElementTypeTextField", value: "GIFT-1", own: "Type GIFT-1 into the Gift card code field"},
	{platform: "iOS", kind: "type", selector: "classchain=**/XCUIElementTypeSecureTextField[`placeholderValue == \"Password\"`]", class: "XCUIElementTypeSecureTextField", secret: true, own: "Type a secret into the Password field"},
	{platform: "iOS", kind: "scroll", selector: "accessibility-id=shop_list", finger: "up", own: "Scroll down the list"},
	{platform: "iOS", kind: "scroll", selector: "accessibility-id=shop_list", finger: "down", own: "Scroll up the list"},
	{platform: "iOS", kind: "scroll", selector: "accessibility-id=shop_list", finger: "left", own: "Scroll right in the list"},
	{platform: "iOS", kind: "scroll", selector: "accessibility-id=shop_list", finger: "right", own: "Scroll left in the list"},
	{platform: "iOS", kind: "back", own: "Go back"},
	{platform: "iOS", kind: "enter", own: "Press Enter"},
	{platform: "iOS", kind: "home", own: "Press home"},
	{platform: "iOS", kind: "open_app", value: shopIOS, own: "Open " + shopIOS},
	{platform: "iOS", kind: "stop_app", value: shopIOS, own: "Stop " + shopIOS},
}

// verbs is what a step's sentence may begin with: what is done.
var verbs = []string{"Tap ", "Long-press ", "Type ", "Scroll ", "Go back", "Press ", "Open ", "Stop "}

func wholeSentence(words string) bool {
	if strings.Contains(words, "the element") {
		return false
	}
	for _, v := range verbs {
		if strings.HasPrefix(words, v) {
			return true
		}
	}
	return false
}

func TestEveryKindOfStepHasTheAgentsSentenceWhateverTheAIToolSaid(t *testing.T) {
	kinds := map[string]bool{}
	for _, c := range everyKind {
		kinds[c.platform+" "+c.kind] = true
		for _, way := range []struct {
			name string
			e    entry
		}{
			{"said the agent's own sentence", c.entry(c.own, c.own, false)},
			{"said other words", c.entry("do the next thing", c.own, false)},
			{"its words were taken", c.entry("do the next thing", "do the next thing", true)},
			{"its words were taken, and were the agent's own", c.entry(c.own, c.own, true)},
		} {
			got := wordsOf(way.e)
			if c.kind == "type" { // a step that types says what and where from its value: as add does
				s := Step{Value: c.value, Into: intoOf(got, c.value)}
				s.typed(c.secret)
				got = s.Instruction
			}
			if got != c.own || !wholeSentence(got) {
				t.Errorf("%s %s <%s>, %s: %q, want %q", c.platform, c.kind, c.selector, way.name, got, c.own)
			}
		}
	}
	for _, platform := range []string{"Android", "iOS"} {
		for _, kind := range []string{"tap", "longpress", "type", "scroll", "back", "enter", "home", "open_app", "stop_app"} {
			if !kinds[platform+" "+kind] {
				t.Errorf("no %s %s", platform, kind)
			}
		}
	}
}

// WHAT A LOG HOLDS IS NEVER "the element", nor a sentence without a verb, whatever is missing from it.
func TestARemadeSentenceIsWholeWithNothingToGoOn(t *testing.T) {
	kinds := []string{"tap", "longpress", "type", "scroll", "back", "enter", "home", "recents", "open_app", "stop_app", "wake"}
	for _, kind := range kinds {
		for _, e := range []entry{
			{Tool: kind, OK: true, Step: &sessionlog.Step{Kind: kind, SaidTaken: true, Instruction: "x", Said: "x"}},
			{Tool: kind, OK: true, Step: &sessionlog.Step{Kind: kind, SaidTaken: true}, Element: &sessionlog.Element{}, Point: &sessionlog.Point{X: 1, Y: 2}},
			{Tool: kind, OK: true, Step: &sessionlog.Step{Kind: kind, SaidTaken: true, Secret: true, Selector: "classchain=**/XCUIElementTypeOther[4]"},
				Element: &sessionlog.Element{Class: "XCUIElementTypeOther"}},
		} {
			if got := wordsOf(e); !wholeSentence(got) {
				t.Errorf("%s: %q", kind, got)
			}
		}
	}
}

// AN ANDROID SESSION WHERE THE AI TOOL SAID THE AGENT'S OWN SENTENCES: the steps are those sentences, as when it said other words.
func TestAnAndroidSessionThatSaysTheAgentsSentences(t *testing.T) {
	agents := func(e entry) entry { e.Step.Said = e.Step.Instruction; return e }
	others := func(e entry) entry { e.Step.Said = "next"; return e }
	for _, say := range []func(entry) entry{agents, others} {
		got := Of([]entry{say(opens(shop)), say(taps("Cart")), say(touch("long_press", "longpress", "Row", nil)), say(types("ada", "Name")),
			say(types("pw", "Password", secret)), say(scrolls("up", "page")), say(presses("back")), say(presses("enter"))}, 0, 0)
		var steps []string
		for _, s := range got.Steps {
			steps = append(steps, s.Instruction)
		}
		if want := "Tap the Cart button|Long-press the Row button|Type ada into the Name field|Type a secret into the Password field|Scroll down the list|Go back|Press Enter"; strings.Join(steps, "|") != want {
			t.Errorf("%s\nwant\n%s", strings.Join(steps, "|"), want)
		}
	}
}
