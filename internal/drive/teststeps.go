package drive

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── WHAT THIS SESSION WOULD BE AS A TEST ─────────────────────────────────────────────────────────────────────────────
//
// IT READS WHAT THIS DESK DID, kept in its memory, and nothing else: no other session, no file, no phone. It sends nothing. What makes a step
// is teststeps' to say; this file says it in words.

// testSteps is the tool test_steps.
func (d *Desk) testSteps(_ context.Context, g given) mcp.Answer {
	from, to, err := d.rangeOf(g)
	if err != nil {
		return failed(err)
	}
	t := d.test(from, to)
	words := testWords(t)
	if len(t.Steps) > 0 && len(t.Holes()) == 0 && t.Opened && d.besideNumber(t) {
		words += "\n" + numberByText
	}
	return answer(words)
}

// numberByText is said where a check on a number that the screen shows would be found so: the text is not in the check's own words.
const numberByText = "A check on a number may be found by a text near it, which is then saved with the check."

// rangeOf is the step numbers a call gives, 0 for one it does not.
func (d *Desk) rangeOf(g given) (from, to int, err error) {
	last := len(d.done)
	for _, end := range []struct {
		name string
		n    *int
	}{{"from", &from}, {"to", &to}} {
		given := g.number(end.name)
		if given == nil || last == 0 {
			continue
		}
		if *end.n = int(*given); *end.n < 1 || *end.n > last {
			return 0, 0, sayf("There is no step %d: this session has steps 1 to %d. Leave from and to out for what was done since the app was last opened.", *end.n, last)
		}
	}
	if from > 0 && to > 0 && from > to {
		return 0, 0, sayf("from is %d and to is %d, so there is nothing between them. Give the first step as from.", from, to)
	}
	return from, to, nil
}

// test is what actions from to to are as a test. A TEXT TYPED BEFORE IT WAS CALLED A SECRET is one too, so each is asked again now.
func (d *Desk) test(from, to int) teststeps.Test {
	session := slices.Clone(d.done)
	for i, e := range session {
		if e.Step == nil || len(d.secrets) == 0 {
			continue
		}
		s := *e.Step
		s.Value, s.Instruction, s.Said = d.mask(s.Value), d.mask(s.Instruction), d.mask(s.Said)
		if d.mask(s.Selector) != s.Selector || d.mask(s.ScrollContainer) != s.ScrollContainer {
			s.Addressable = false
		}
		session[i].Step = &s
	}
	t := teststeps.Of(session, from, to)
	if on := d.driverOf(t.Platform); on != nil {
		t.Noun = on.Words(t.Phone).Noun
	}
	return t
}

// driverOf is the platform of that name, the Desk's own when none has it.
func (d *Desk) driverOf(platform string) Driver {
	for _, one := range append([]Driver{d.Driver}, d.Also...) {
		if one != nil && one.Platform() == platform {
			return one
		}
	}
	return d.Driver
}

// testWords is a test in words: its steps under their numbers, what is left out, and one thing to do next.
func testWords(t teststeps.Test) string {
	left := leftOutWords(t)
	if len(t.Steps) == 0 {
		lines := append([]string{"There is nothing to save yet."}, left...)
		if len(t.Earlier) > 0 {
			return strings.Join(append(lines, earlierWords(t)), "\n")
		}
		return strings.Join(append(lines, "Open the app and use it first, then ask again."), "\n")
	}

	var numbers, words []string
	var logins, placed []int
	var unshown []string
	for i, s := range t.Steps {
		if i > 0 && s.Kind == "enter" && t.Steps[i-1].Kind == "type" && slices.Contains(t.Steps[i-1].Actions, s.Actions[0]) {
			words[len(words)-1] += ", then press Enter" // typed and entered in one action, which has one number
			continue
		}
		if s.NeedsLogin {
			logins = append(logins, s.Actions...)
		}
		if s.ByPlace {
			placed = append(placed, s.Actions...)
		}
		numbers, words = append(numbers, commas(s.Actions)), append(words, stepWords(s))
		if by := unseenIn(s.Texts, words[len(words)-1]); len(by) > 0 {
			unshown = append(unshown, fmt.Sprintf("step %s by %s", list(s.Actions), strings.Join(by, " and ")))
		}
	}
	width := 0
	for _, n := range numbers {
		width = max(width, len(n))
	}
	lines := []string{fmt.Sprintf("A test of %s, %s:", t.App, counted(len(t.Steps), "step"))} // as many as a save sends, and NthCase then says: a text and its Enter are two on one line
	for i := range words {
		lines = append(lines, fmt.Sprintf(" %*s  %s", width, numbers[i], words[i]))
	}
	lines = append(lines, left...)
	if len(t.Earlier) > 0 {
		lines = append(lines, earlierWords(t))
	}
	if len(logins) > 0 {
		step, _ := stepsWords(logins)
		lines = append(lines, step+" typed a secret, which is never saved: the test needs a saved login there.")
	}
	if len(placed) > 0 {
		lines = append(lines, byPlaceWords(placed, orElse(t.Noun, "phone")))
	}
	if len(unshown) > 0 {
		lines = append(lines, "Found by a text that is not whole in the words above, and is saved with the test: "+strings.Join(unshown, ", ")+".")
	}
	const checksNothing = "It checks nothing yet."
	holes := t.Holes()
	switch {
	case len(holes) > 0:
		lines = append(lines, checksNothing, holeWords(t, holes))
	case !t.Opened:
		lines = append(lines, checksNothing, notOpened)
	default:
		lines = append(lines, checksNothing+" Give save_test a text the screen should show.")
	}
	return strings.Join(lines, "\n")
}

// unseenIn is the texts that words do not hold whole, each in quotes.
func unseenIn(texts []string, words string) (quoted []string) {
	for _, text := range texts {
		if !strings.Contains(oneSpace(words), oneSpace(text)) {
			quoted = append(quoted, strconv.Quote(text))
		}
	}
	return quoted
}

func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// byPlaceWords says which steps find what they touch only by its place among others named like it, and what makes such a step sure.
func byPlaceWords(numbers []int, noun string) string {
	step, _ := stepsWords(numbers)
	if len(numbers) == 1 {
		return step + " finds what it touches only by its place among others like it, so on another " + noun +
			" it may touch another one: give that element a name of its own in the app."
	}
	return step + " find what they touch only by its place among others like it, so on another " + noun +
		" they may touch other ones: give those elements names of their own in the app."
}

const notOpened = "The app was not opened before these steps, and a test begins by opening it. Stop the app, open it, do the steps again, then ask again."

// stepWords is a step's sentence with all of the text it types: what is shown is what a save would send.
func stepWords(s teststeps.Step) string {
	if s.Kind != "type" || s.NeedsLogin {
		return s.Instruction
	}
	text := s.Value
	if text != strings.Join(strings.Fields(text), " ") {
		text = strconv.Quote(text) // a space at its end, or two together, would not be seen
	}
	return "Type " + text + " into " + s.Into
}

// deeds is what each tool did, as one thing and as several.
var deeds = map[string][2]string{
	"tap": {"a tap", "taps"}, "long_press": {"a long press", "long presses"}, "type": {"a typed text", "typed texts"},
	"scroll": {"a scroll", "scrolls"}, "press": {"a key press", "key presses"}, "open_app": {"an app opening", "app openings"},
	"stop_app": {"an app stop", "app stops"}, "install": {"an install", "installs"}, "uninstall": {"an uninstall", "uninstalls"},
	"clear_data": {"a clearing of an app's data", "clearings of an app's data"},
}

// leftOutWords is the line of what is no step, like with like, none when there is nothing.
func leftOutWords(t teststeps.Test) []string {
	left := t.LeftOut
	var order []string
	numbers := map[string][]int{}
	several := map[string]string{}
	for _, l := range left {
		one, more := leftWords(l, t.Platform, orElse(t.Noun, "phone"))
		if numbers[one] == nil {
			order = append(order, one)
		}
		numbers[one], several[one] = append(numbers[one], l.Action), more
	}
	if len(order) == 0 {
		return nil
	}
	parts := make([]string, len(order))
	for i, one := range order {
		words := one
		if len(numbers[one]) > 1 {
			words = several[one]
		}
		parts[i] = list(numbers[one]) + ", " + words
	}
	return []string{"Left out: " + strings.Join(parts, "; ") + "."}
}

// leftWords is why an action is no step, said of one and of several.
func leftWords(l teststeps.LeftOut, platform, noun string) (one, several string) {
	deed := deeds[l.Tool]
	if deed[0] == "" {
		deed = [2]string{"a call of " + l.Tool, "calls of " + l.Tool}
	}
	of := func(tail string) (string, string) { return deed[0] + " " + tail, deed[1] + " " + tail }
	same := func(words string) (string, string) { return words, words }
	switch l.Why {
	case teststeps.Failed:
		return of("that did not work")
	case teststeps.Dead:
		return of("that changed nothing")
	case teststeps.DeadEnter:
		return same("Enter, which changed nothing")
	case teststeps.OtherPhone:
		return of("on another " + noun)
	case teststeps.OtherApp:
		return of("in " + l.App)
	case teststeps.OpenedOther:
		return same("opening " + l.App)
	case teststeps.OpenedAgain:
		return same("opening the app again")
	case teststeps.Stopped:
		return same("stopping " + l.App)
	case teststeps.Home:
		return same("Home")
	case teststeps.Recents:
		return same("Recents")
	case teststeps.Permission:
		return of("on " + orElse(platform, "the phone") + "'s question for a permission, which a test is not asked")
	case teststeps.Question:
		return of("on a question of " + orElse(platform, "the system") + "'s own, which a test is not asked")
	case teststeps.WebPage:
		return of("inside a web page")
	case teststeps.NoName:
		return of("on something without a name")
	case teststeps.BeforeFrom:
		return of("that came before from")
	}
	if l.Tool == "press" {
		return same("waking the " + noun)
	}
	return deed[0], deed[1]
}

func orElse(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// earlierWords says which steps came before the app was last opened, and how to have them.
func earlierWords(t teststeps.Test) string {
	step, _ := stepsWords(t.Earlier)
	those := "those"
	if len(t.Earlier) == 1 {
		those = "that one"
	}
	return fmt.Sprintf("%s came before the app was last opened. For a test of %s instead, give from %d and to %d.", step, those, t.EarlierFrom, t.EarlierTo)
}

// holeWords says what makes the steps after it start where a test never gets, and what to do about it.
func holeWords(t teststeps.Test, holes []teststeps.LeftOut) string {
	var order []string
	numbers := map[string][]int{}
	web, before := false, 0
	for _, h := range holes {
		does := map[teststeps.Reason]string{
			teststeps.OtherApp:    "%s done in " + h.App + ", and a test stays in one app",
			teststeps.OpenedOther: "%s the opening of " + h.App + ", and a test stays in one app",
			teststeps.OpenedAgain: "%s the app's second opening, and a test opens it once",
			teststeps.Stopped:     "%s the stop of an app, and a test cannot do that",
			teststeps.Home:        "%s a press of Home, and a test cannot do that",
			teststeps.Recents:     "%s a press of Recents, and a test cannot do that",
			teststeps.WebPage:     "%s inside a web page, where these steps cannot find anything again",
			teststeps.NoName:      "%s on something without a name, which a test cannot find again",
			teststeps.BeforeFrom:  "%s left out by from",
		}[h.Why]
		web = web || h.Why == teststeps.WebPage
		if h.Why == teststeps.BeforeFrom && before == 0 {
			before = h.Action
		}
		if numbers[does] == nil {
			order = append(order, does)
		}
		numbers[does] = append(numbers[does], h.Action)
	}
	var said []string
	for _, does := range order {
		step, was := stepsWords(numbers[does])
		said = append(said, step+" "+fmt.Sprintf(does, was)+".")
	}
	said = append(said, "The steps after that would start on a screen the test never reaches.")

	next := "Do it again without that"
	if web {
		next = "Record this part with NthCase's Recorder instead"
	}
	first := holes[0].Action
	if before > 0 {
		next = fmt.Sprintf("Give from %d", before)
	} else if t.Steps[0].Actions[0] < first {
		next += fmt.Sprintf(", or end before it: give to %d", first-1)
	}
	return strings.Join(append(said, next+"."), " ")
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// stepsWords is "Step 7" and "was", or "Steps 3 and 6" and "were".
func stepsWords(numbers []int) (steps, was string) {
	if len(numbers) == 1 {
		return fmt.Sprintf("Step %d", numbers[0]), "was"
	}
	return "Steps " + list(numbers), "were"
}

// listed is how many numbers are told one by one.
const listed = 12

// list is numbers as a person says them: 3, 6 and 9.
func list(numbers []int) string {
	n := len(numbers)
	if n == 1 {
		return strconv.Itoa(numbers[0])
	}
	if n > listed {
		return fmt.Sprintf("%d to %d (%d of them)", numbers[0], numbers[n-1], n)
	}
	return commas(numbers[:n-1]) + " and " + strconv.Itoa(numbers[n-1])
}

func commas(numbers []int) string {
	words := make([]string, len(numbers))
	for i, n := range numbers {
		words[i] = strconv.Itoa(n)
	}
	return strings.Join(words, ", ")
}
