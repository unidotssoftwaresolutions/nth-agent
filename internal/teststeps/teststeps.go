// Package teststeps turns what an AI tool did to a phone, as the session log has it (internal/sessionlog), into the steps of a test of one
// app. ONLY WHAT WAS DONE MAKES A STEP: nothing here takes a step, an address or a sentence from the AI tool. It touches no phone, reads no
// file and opens no connection.
//
// AN ACTION'S NUMBER is its place in the session, counted from 1, looks and failures included. `mcp log` shows the same numbers.
//
// WHAT A STEP IS NOT MADE OF IS SAID, never dropped in silence (LeftOut); only calls that looked are passed over. AN ACTION LEFT OUT THAT MOVED
// THE APP TO ANOTHER SCREEN IS A HOLE when a step follows it: that step would begin on a screen the test never reaches.
package teststeps

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// Step is one step of a test, in the form NthCase takes a recorded one.
type Step struct {
	Order           int    `json:"order"`
	Instruction     string `json:"instruction"`
	Kind            string `json:"kind"` // tap, longpress, type, scroll, back or enter
	Selector        string `json:"selector,omitempty"`
	Value           string `json:"value,omitempty"`
	Direction       string `json:"direction,omitempty"` // of a scroll: up and down are the way the content goes, left and right the finger's
	ScrollContainer string `json:"scrollContainer,omitempty"`
	Expected        string `json:"expected,omitempty"` // what the screen then shows; the log knows of none, so nothing here sets it

	// NeedsLogin is a step that typed a secret. It has no Value, and cannot run until a person says which saved login it is.
	NeedsLogin bool `json:"needsLogin,omitempty"`

	Actions []int  `json:"-"` // the numbers of the actions it was made of
	Into    string `json:"-"` // of typing: the field, in the words of Instruction
	// ByPlace: Selector counts the element's place among others named like it, which on another device may be another one's.
	ByPlace bool `json:"-"`
	// Texts is the texts of the screen that Selector and ScrollContainer find their element by. Its sentence may show another one, or the beginning of one.
	Texts  []string `json:"-"`
	unique bool     // Selector names one element without counting
	// anchor is the text near the element that Selector finds it by, when others are named like it; anchorAt is that text's own address.
	anchor, anchorAt string
}

// Reason is why an action is no step.
type Reason string

// The reasons.
const (
	Failed      Reason = "failed"       // it did not work
	Dead        Reason = "dead"         // nothing on the screen changed
	DeadEnter   Reason = "dead enter"   // text was typed, and the Enter after it changed nothing
	OtherPhone  Reason = "other phone"  // it was done on another phone
	OtherApp    Reason = "other app"    // it was done in another app
	OpenedOther Reason = "opened other" // it opened another app
	OpenedAgain Reason = "opened again" // it opened the app again; a test opens it once
	Stopped     Reason = "stopped"      // it stopped an app
	Home        Reason = "home"
	Recents     Reason = "recents"
	Permission  Reason = "permission" // it answered Android's question for a permission, which a run of a test is never asked
	Question    Reason = "question"   // it answered a question the system itself put in front of the app, or in its window, which a run of a test is never asked either
	WebPage     Reason = "web page"   // it was done inside a web page
	NoName      Reason = "no name"    // what it was on has no address
	Prepared    Reason = "prepared"   // it woke the phone, or changed which apps are on it
	BeforeFrom  Reason = "before from"
)

// LeftOut is an action that is no step.
type LeftOut struct {
	Action int
	Tool   string
	App    string // the app it was done in, or the one it opened or stopped
	Why    Reason
	Hole   bool // it moved the app to another screen, and a step follows it

	moved bool
}

// Test is what a session, or a part of it, is as a test.
type Test struct {
	App      string
	Platform string // of the phone it was done on, as NthCase takes it
	Phone    string // the id of that phone
	Noun     string // what that platform's devices are called in words, "phone" when nobody said
	From, To int    // the actions it was made from
	Opened   bool   // the app was opened before its first step, as every test opens it
	Steps    []Step
	LeftOut  []LeftOut

	// Earlier is the actions that would be steps and came before the app was last opened, when nobody asked for a range. EarlierFrom and
	// EarlierTo are the range that holds the last of them.
	Earlier                []int
	EarlierFrom, EarlierTo int
}

// Holes is the actions left out that make the steps after them start on a screen the test never reaches.
func (t Test) Holes() []LeftOut {
	var holes []LeftOut
	for _, l := range t.LeftOut {
		if l.Hole {
			holes = append(holes, l)
		}
	}
	return holes
}

// looks is the tools that touch nothing.
var looks = []string{"devices", "elements", "screen", "apps", "logs"}

// Looks says whether a tool only looks.
func Looks(tool string) bool { return slices.Contains(looks, tool) }

// Of is the test that actions from to to make, both counted from 1 and both included; 0 is one not given. Left out, from is where the app was
// last opened and to is the last action. The app is the one opened last by then; in a session that opened none, the one last used.
func Of(session []sessionlog.Entry, from, to int) Test {
	if to <= 0 || to > len(session) {
		to = len(session)
	}
	opening := lastOpening(session[:to], "", "")
	t := Test{To: to}
	phone := ""
	if opening > 0 {
		e := session[opening-1]
		t.App, t.Platform, phone = e.Step.Value, platformOf(e), phoneOf(e)
	} else {
		for _, e := range session[:to] {
			if app := appOf(e); e.OK && e.Step != nil && app != "" && !asks(e) && !e.Question {
				t.App, t.Platform, phone = app, platformOf(e), phoneOf(e)
			}
		}
	}
	asked := from > 0
	if !asked {
		from = max(opening, 1)
	}
	t.From = from
	t.Phone = phone
	m := maker{Test: &t, phone: phone}
	if asked {
		if began := lastOpening(session[:min(from, to)], t.App, phone); began > 0 {
			t.Opened = true
			for n := began + 1; n < from; n++ { // what was done since the app opened, and is not asked for
				if e := session[n-1]; !Looks(e.Tool) && e.OK {
					if why, moved := m.leaves(e); moved || (why == "" && changed(e) != no) {
						t.LeftOut = append(t.LeftOut, LeftOut{Action: n, Tool: e.Tool, App: appOf(e), Why: BeforeFrom, moved: true})
					}
				}
			}
		}
	} else if opening > 1 {
		t.earlier(session[:opening-1])
	}
	for n := from; n <= to; n++ {
		m.take(n, session[n-1])
	}
	for i := range t.Steps {
		t.Steps[i].Order = i + 1
	}
	return t
}

// earlier notes the steps of what came before the app was last opened.
func (t *Test) earlier(session []sessionlog.Entry) {
	before := Of(session, 0, 0)
	t.Earlier, t.EarlierFrom, t.EarlierTo = before.Earlier, before.EarlierFrom, before.EarlierTo
	if len(before.Steps) > 0 {
		t.EarlierFrom, t.EarlierTo = before.From, before.To
	}
	for _, s := range before.Steps {
		t.Earlier = append(t.Earlier, s.Actions...)
	}
	slices.Sort(t.Earlier)
	t.Earlier = slices.Compact(t.Earlier) // a text and its Enter are one action
}

// lastOpening is the number of the last action that opened app on phone, 0 when none did. "" is any app, and any phone.
func lastOpening(session []sessionlog.Entry, app, phone string) int {
	for n := len(session); n > 0; n-- {
		if e := session[n-1]; e.OK && e.Step != nil && e.Step.Kind == "open_app" && (app == "" || e.Step.Value == app) && (phone == "" || phoneOf(e) == phone) {
			return n
		}
	}
	return 0
}

func phoneOf(e sessionlog.Entry) string {
	if e.Device == nil {
		return ""
	}
	return e.Device.ID
}

func platformOf(e sessionlog.Entry) string {
	if e.Device == nil {
		return ""
	}
	return e.Device.Platform
}

// appOf is the app an action was done in, or the one it opened or stopped. "" when the phone did not say.
func appOf(e sessionlog.Entry) string {
	switch {
	case e.Step != nil && (e.Step.Kind == "open_app" || e.Step.Kind == "stop_app"):
		return e.Step.Value
	case e.App == "" && e.Element != nil:
		return e.Element.Package
	}
	return e.App
}

// asks says whether an action was done on the platform's question for a permission: as the phone said it, else by the app's name.
func asks(e sessionlog.Entry) bool {
	if e.Asks != nil {
		return *e.Asks
	}
	return AsksPermission(appOf(e))
}

// AsksPermission says whether an app has the name of the part of Android that asks a person for a permission. Where a phone can be asked, a name is not
// enough: any app may choose one like it (drive, Look.Asks).
func AsksPermission(app string) bool {
	return strings.HasSuffix(app, ".permissioncontroller") || strings.HasSuffix(app, ".packageinstaller")
}

// change is whether an action changed the screen, as far as the log can tell.
type change int

const (
	untold change = iota
	no
	yes
)

func changed(e sessionlog.Entry) change {
	switch {
	case e.ScreenChanged == nil:
		return untold
	case *e.ScreenChanged:
		return yes
	}
	return no
}

// maker makes a test of one action after another.
type maker struct {
	*Test
	phone string
}

// leaves says why an action that worked is no step, "" when it is one; and whether leaving it out leaves the app on another screen than the
// person saw next. WHAT CANNOT BE TOLD COUNTS AS MOVED: a hole that is named can be looked at.
func (m *maker) leaves(e sessionlog.Entry) (why Reason, moved bool) {
	moved = e.Step != nil && changed(e) != no
	if phoneOf(e) != m.phone {
		return OtherPhone, false
	}
	if e.Step == nil {
		return Prepared, false
	}
	switch e.Step.Kind {
	case "open_app":
		if e.Step.Value == m.App {
			return OpenedAgain, moved
		}
		return OpenedOther, moved
	case "stop_app":
		return Stopped, moved
	case "home":
		return Home, moved
	case "recents":
		return Recents, moved
	}
	app := appOf(e)
	switch {
	case asks(e):
		return Permission, false // the test is never asked, so its next step begins where this one's did
	case e.Question:
		return Question, false // as a permission: it is the system's, whatever app it seems to be in
	case app != "" && app != m.App:
		return OtherApp, moved
	case changed(e) == no && e.Step.Kind != "type": // a field may have held that text already
		return Dead, false
	case e.InWebPage:
		return WebPage, moved
	}
	switch e.Step.Kind {
	case "tap", "longpress", "type":
		if e.Step.Selector == "" || !e.Step.Addressable {
			return NoName, moved
		}
	}
	return "", false
}

func (m *maker) take(n int, e sessionlog.Entry) {
	if Looks(e.Tool) {
		return
	}
	out := LeftOut{Action: n, Tool: e.Tool, App: appOf(e)}
	if !e.OK {
		out.Why = Failed
		m.LeftOut = append(m.LeftOut, out)
		return
	}
	out.Why, out.moved = m.leaves(e)
	if out.Why == OpenedAgain && len(m.Steps) == 0 { // every test begins with this, so nothing before it matters
		m.Opened = true
		m.forget()
		return
	}
	if out.Why != "" {
		m.LeftOut = append(m.LeftOut, out)
		return
	}
	if len(m.Steps) == 0 && !m.Opened {
		m.forget() // however the person came to the app, the test opens it
	}
	for i := range m.LeftOut {
		m.LeftOut[i].Hole = m.LeftOut[i].Hole || m.LeftOut[i].moved
	}
	m.add(n, e)
}

func (m *maker) forget() {
	for i := range m.LeftOut {
		m.LeftOut[i].moved = false
	}
}

func (m *maker) add(n int, e sessionlog.Entry) {
	s := Step{Kind: e.Step.Kind, Instruction: wordsOf(e), Actions: []int{n}}
	switch s.Kind {
	case "enter":
		s.Instruction = pressEnter
	case "scroll":
		s.Direction = turned(e.Step.Direction)
		if e.Step.Addressable {
			s.ScrollContainer, s.Texts = e.Step.ScrollContainer, e.Step.Texts
		}
	case "tap", "longpress":
		s.Selector, s.unique, s.Texts = e.Step.Selector, e.Step.Unique, e.Step.Texts
		s.anchored(e.Step)
	case "type":
		s.Selector, s.unique, s.Value, s.Texts = e.Step.Selector, e.Step.Unique, e.Step.Value, e.Step.Texts
		s.anchored(e.Step)
		s.Into = intoOf(s.Instruction, s.Value)
		s.typed(e.Step.Secret || strings.Contains(s.Value, sessionlog.Hidden))
		if given, _ := e.Arguments["clear"].(bool); given || !m.joined(s) {
			m.until(s)
			m.Steps = append(m.Steps, s)
		}
		if enter, _ := e.Arguments["enter"].(bool); enter {
			if changed(e) == no {
				m.LeftOut = append(m.LeftOut, LeftOut{Action: n, Tool: e.Tool, App: appOf(e), Why: DeadEnter})
				return
			}
			m.Steps = append(m.Steps, Step{Kind: "enter", Instruction: pressEnter, Actions: []int{n}})
		}
		return
	}
	m.until(s)
	m.Steps = append(m.Steps, s)
}

const pressEnter = "Press Enter"

// anchored keeps how the step's element is told from others named like it: by a text near it, or only by its place among them.
func (s *Step) anchored(from *sessionlog.Step) {
	s.ByPlace = from.ByPlace && !from.Unique
	if from.Anchor != "" && from.AnchorSelector != "" {
		s.anchor, s.anchorAt = from.Anchor, from.AnchorSelector
	}
}

// typed sets the words of a step that types. A SECRET'S STEP HOLDS NO VALUE, and no name for it.
func (s *Step) typed(secret bool) {
	what := TypedWords(s.Value)
	if s.NeedsLogin = secret; secret {
		s.Value, what = "", "a secret"
	}
	s.Instruction = "Type " + what + " into " + s.Into
}

// joined adds a text to the one typed before it into the same field. The phone adds the second to the first; a run leaves exactly the text of
// its step in the field, so two steps would leave the second alone. A tap on that field between the two empties nothing.
func (m *maker) joined(s Step) bool {
	i := len(m.Steps) - 1
	for i >= 0 && m.Steps[i].Kind == "tap" && m.Steps[i].Selector == s.Selector {
		i--
	}
	if i < 0 || m.Steps[i].Kind != "type" || m.Steps[i].Selector != s.Selector {
		return false
	}
	first := &m.Steps[i]
	first.Value += s.Value
	first.Actions = append(first.Actions, s.Actions...)
	first.typed(first.NeedsLogin || s.NeedsLogin)
	return true
}

// until makes one step of several scrolls the same way before a step on an element: scroll until that element shows. A phone with another
// screen needs more of them, or fewer. ONLY UP AND DOWN, and only to an element that is known without counting: sideways, a run takes an element
// for the thing to swipe, and the third of several alike is another one after each scroll. AN ELEMENT NAMED LIKE OTHERS AND FOUND BY THE TEXT
// NEAR IT is scrolled to by that text: it shows when its text does, and a run reads where a scroll ends by the forms of an element's own handle.
func (m *maker) until(s Step) {
	at := len(m.Steps)
	if s.Selector == "" || !s.unique || at == 0 {
		return
	}
	last := m.Steps[at-1]
	for at > 0 && m.Steps[at-1].Kind == "scroll" && m.Steps[at-1].Direction == last.Direction && m.Steps[at-1].ScrollContainer == last.ScrollContainer {
		at--
	}
	if len(m.Steps)-at < 2 || (last.Direction != "up" && last.Direction != "down") {
		return
	}
	one := m.Steps[at]
	one.Actions = slices.Clone(one.Actions)
	for _, more := range m.Steps[at+1:] {
		one.Actions = append(one.Actions, more.Actions...)
	}
	one.Selector, one.Texts = s.Selector, append(slices.Clone(one.Texts), s.Texts...)
	if s.anchorAt != "" {
		one.Selector, one.Texts = s.anchorAt, append(slices.Clone(m.Steps[at].Texts), s.anchor)
	}
	one.Instruction = plain(one.Instruction + " until " + targetOf(s) + " shows")
	m.Steps = append(m.Steps[:at], one)
}

// turned is the way a test's scroll goes, from the way the finger went: up and down are the content's in a test, left and right the finger's.
func turned(f sessionlog.Finger) string {
	switch f {
	case "up":
		return "down"
	case "down":
		return "up"
	}
	return string(f)
}

// ── WORDS ────────────────────────────────────────────────────────────────────────────────────────────────────────────

// typedLong is how much of a typed text a step's sentence holds. Its value holds all of it.
const typedLong = 60

// TypedWords is a typed text as a step's sentence has it.
func TypedWords(text string) string {
	words := screen.Readable(text)
	if words == "" {
		return "a space"
	}
	if r := []rune(words); len(r) > typedLong {
		return strings.TrimSpace(string(r[:typedLong-1])) + "…"
	}
	return words
}

// WithNoun is a name and what kind of thing it names, unless the name says so itself.
func WithNoun(name, noun string) string {
	if noun == "" || strings.HasSuffix(strings.ToLower(name), noun) {
		return name
	}
	return name + " " + noun
}

// intoOf is the field in the sentence of a step that types.
func intoOf(instruction, value string) string {
	for _, what := range []string{TypedWords(value), "a secret"} {
		if into, ok := strings.CutPrefix(instruction, "Type "+what+" into "); ok {
			return into
		}
	}
	if at := strings.LastIndex(instruction, " into "); at >= 0 {
		return instruction[at+len(" into "):]
	}
	return "the field"
}

// wordsOf is an action's sentence. THE AI TOOL'S OWN WORDS ARE NO PART OF A TEST: the log takes them where nothing names what was touched, and
// says so (SaidTaken); there the sentence is made again from what the phone said of it. WHERE THE WORDS CAME FROM IS READ, NEVER GUESSED: an AI
// tool may say the agent's own sentence word for word, and that sentence stays.
func wordsOf(e sessionlog.Entry) string {
	s := e.Step
	switch {
	case s.SaidTaken:
		return remade(e)
	case s.Kind == "scroll":
		return plain(s.Instruction)
	}
	return s.Instruction
}

// remade is an action's sentence, made again from what the log says of it: A WHOLE SENTENCE FOR EVERY KIND, that begins with what is done.
func remade(e sessionlog.Entry) string {
	s := e.Step
	switch s.Kind {
	case "scroll":
		switch s.Direction {
		case "left":
			return "Scroll right in the list"
		case "right":
			return "Scroll left in the list"
		}
		return "Scroll " + turned(s.Direction) + " the list"
	case "back":
		return "Go back"
	case "enter":
		return pressEnter
	case "open_app":
		return "Open " + orThe(s.Value, "app")
	case "stop_app":
		return "Stop " + orThe(s.Value, "app")
	case "tap", "longpress", "type":
	default:
		return "Press " + s.Kind // home and recents, as the agent says them
	}
	n := &screen.Node{}
	if e.Element != nil {
		n.Class, n.ResourceID, n.Password = e.Element.Class, e.Element.ResourceID, e.Element.Password
	}
	does := map[string]string{"tap": "Tap ", "longpress": "Long-press ", "type": "Type " + TypedWords(s.Value) + " into "}[s.Kind]
	if s.Kind == "type" && s.Secret {
		does = "Type a secret into "
	}
	name, noun, of := nameIn(s.Selector), n.Noun(), ""
	if s.Anchor != "" { // named like others, and found by the text near it: the words say which
		of = " of " + TypedWords(s.Anchor)
	}
	switch {
	case name != "" && noun == "":
		return does + name + of
	case name != "":
		return does + "the " + WithNoun(name, noun) + of
	case n.IDWords() != "":
		return does + "the " + WithNoun(n.IDWords(), noun) + of
	case noun != "":
		return does + "the " + noun + of
	case e.Point != nil:
		return fmt.Sprintf("%sthe screen at %d,%d", does, e.Point.X, e.Point.Y) // as the agent says what it cannot name
	}
	return does + "the screen"
}

// orThe is a name, or "the" and what kind of thing it would name.
func orThe(name, noun string) string {
	if name == "" {
		return "the " + noun
	}
	return name
}

// nameIn is the name in an address that is one, as a person reads it: Android's by description or text, Apple's by name, label or placeholder.
func nameIn(selector string) string {
	for _, by := range []string{"accessibility-id=", "text="} {
		if name, ok := strings.CutPrefix(selector, by); ok {
			return TypedWords(name)
		}
	}
	if name := screen.NameInChain(selector); name != "" {
		return TypedWords(name)
	}
	for _, by := range []*regexp.Regexp{ownInXPath, ownFromParent} { // found by the text near it: its own name is the last part
		if m := by.FindStringSubmatch(selector); m != nil {
			return TypedWords(strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(m[1] + m[2]))
		}
	}
	return ""
}

// The own name of an element found by the text near it, as internal/screen writes such an address: the last step of an XPath by a name, a label,
// a text or a description, or what UiAutomator's search from a parent looks for by its text or its description.
var (
	ownInXPath    = regexp.MustCompile(`^xpath=//\*\[@[\w-]+=(?:"[^"]*"|'[^']*')\](?:/\.\.)+//(?:\*|[\w.]+)\[@(?:name|label|text|content-desc)=(?:"([^"]*)"|'([^']*)')\]$`)
	ownFromParent = regexp.MustCompile(`^uiautomator=new UiSelector\(\)\.(?:text|description)\("(?:\\.|[^"\\])*"\)\.fromParent\(new UiSelector\(\)\.(?:text|description)\("((?:\\.|[^"\\])*)"\)\)()$`)
)

// targetOf is what a step is on, in words.
func targetOf(s Step) string {
	if s.anchor != "" {
		return TypedWords(s.anchor)
	}
	if name := nameIn(s.Selector); name != "" {
		return name
	}
	if s.Into != "" {
		return s.Into
	}
	return strings.TrimPrefix(strings.TrimPrefix(s.Instruction, "Tap "), "Long-press ")
}

// plain is a scroll's sentence without quotes and brackets: what stands in them there is read as the thing to scroll to.
func plain(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer(`"`, " ", "“", " ", "”", " ", "(", " ", ")", " ").Replace(s)), " ")
}
