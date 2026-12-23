package drive

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── WHAT A CHECK READS ───────────────────────────────────────────────────────────────────────────────────────────────
//
// NthCase looks for a text on the whole screen only when it holds a word: a bare number is there by accident too, in a clock, a date or another
// price. A check on one is made only when it names the element that shows it. THE AGENT FINDS THAT ELEMENT: it read the screen after the step, and
// the AI tool never names an address. When several show the text it is asked which, by an id it is given for that.
//
// WHAT IS KEPT FOR THIS is the last screen read after each action, in memory, for as long as this agent runs. Nothing of it is in the session's log,
// and only the one address leaves the computer.

// reading is the screen as it was last read after one action and before the next on that phone.
type reading struct {
	tree  *screen.Tree // nil when it could not be read, or is no longer kept
	scale screen.Scale
	asked map[string]*screen.Node // the elements the AI tool was asked to choose from, by the ids it was given
}

// readingsKept is how many screens are kept, the newest. A test is shorter.
const readingsKept = 100

// acted begins the screen of the action just recorded, which touched that phone, with what was seen right after it.
func (d *Desk) acted(phone string, after *Look) {
	if d.saw == nil {
		d.saw, d.last = map[int]*reading{}, map[string]int{}
	}
	n := len(d.done)
	d.saw[n], d.last[phone] = &reading{}, n
	d.sees(n, after)
	kept := 0
	for i := n; i > 0; i-- {
		if r := d.saw[i]; r != nil && r.tree != nil {
			if kept++; kept > readingsKept {
				*r = reading{}
				break // those before it are gone already
			}
		}
	}
}

// sees keeps a look as the screen after action n. The latest one with elements on it counts, since a text may come a moment later. One that is the
// same screen again changes nothing, so that the ids given for it stay good.
func (d *Desk) sees(n int, l *Look) {
	r := d.saw[n]
	if r == nil || l == nil || l.Tree == nil || l.Off || l.Locked || (r.tree != nil && r.tree.Fingerprint() == l.Tree.Fingerprint()) {
		return
	}
	*r = reading{tree: l.Tree, scale: l.Scale}
}

// after is the screen a run of t sees after its step at place i: as it was last read before anything else was done in the app. A tap that changed
// nothing, an answer to a question of the system's and a screen turned on again are no part of a run, so what was read after them still counts.
func (d *Desk) after(t teststeps.Test, i int) *reading {
	n := slices.Max(t.Steps[i].Actions)
	last := d.saw[n]
	for n++; n <= t.To; n++ {
		if d.saw[n] == nil || d.done[n-1].Device.ID != t.Phone { // it touched nothing, or another phone
			continue
		}
		if !slices.ContainsFunc(t.LeftOut, func(l teststeps.LeftOut) bool {
			return l.Action == n && (l.Why == teststeps.Dead || l.Why == teststeps.Permission || l.Why == teststeps.Question || l.Why == teststeps.Prepared && l.Tool == "press")
		}) {
			break
		}
		if d.saw[n].tree != nil {
			last = d.saw[n]
		}
	}
	return last
}

// wordLong is how many letters in a row make a word: NthCase looks for a text with one on the whole screen. A LINE OF THIS AGENT'S OWN: where NthCase's
// is another one day, an address too many does no harm, and of one too few NthCase says itself that the check was not made.
const wordLong = 4

func holdsAWord(text string) bool {
	run := 0
	for _, r := range text {
		if r > 0xFFFF || !unicode.IsLetter(r) { // NthCase counts in 16 bits, and a letter beyond them is none there
			run = 0
		} else if run++; run == wordLong {
			return true
		}
	}
	return false
}

// notAnAddress is what NthCase takes in no address: a web address, and the beginning of a reference.
var notAnAddress = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://|\bwww\.|\{\{`)

// reads is the address of the element that shows the text of check c after the step of t at place i, "" when it is sent without one, as every check
// was: a text with a word, and one whose screen was not read, is in a web page, or has nothing to find it by but the text itself. NthCase then says
// whether it was made. An error is a check that cannot be meant as it is, in words, and nothing is sent.
func (d *Desk) reads(t teststeps.Test, i int, c given) (selector string, err error) {
	text := strings.TrimSpace(c.text("shows"))
	if text == "" || strings.TrimSpace(c.text("check")) != "" || holdsAWord(text) {
		return "", nil
	}
	r := d.after(t, i)
	if r == nil || r.tree == nil {
		return "", nil
	}
	address := func(n *screen.Node) string {
		if at, _, ok := d.address(r.tree.CheckAddress(n, text, d.mayBeInOne)); ok {
			return at
		}
		return ""
	}
	step := slices.Max(t.Steps[i].Actions)
	found := r.tree.Showing(text, r.scale)
	switch {
	case len(found) == 0 && slices.ContainsFunc(r.tree.Nodes, func(n *screen.Node) bool { return n.WebPage() && !n.Box.Empty() }):
		return "", nil // not all a web page shows is told
	case len(found) == 0:
		return "", sayf("%q was not on the screen after step %d, so nothing was sent. Give shows as elements tells it, or give after, the step it came after. "+
			"If only the picture shows it, or it should be there and is not, say it in words as check.", clipped(text, 60), step)
	case len(found) == 1:
		return address(found[0]), nil
	case !slices.ContainsFunc(found, func(n *screen.Node) bool { return address(n) != "" }):
		return "", nil // whichever is meant, the check goes without
	}
	if n := r.asked[c.text("id")]; slices.Contains(found, n) {
		return address(n), nil
	}
	return "", trouble{fmt.Sprintf("%q is on the screen more than once after step %d, so nothing was sent. Say which one is meant with its id on that check:\n%s",
		clipped(text, 60), step, strings.Join(d.ask(r, found, text, d.mayBeInOne), "\n"))}
}

// asShown is a check's text as the screen after that step has it. The AI tool was told it without what nobody sees, and a run looks for the text itself.
func (d *Desk) asShown(t teststeps.Test, i int, text string) string {
	if r := d.after(t, i); text != "" && r != nil && r.tree != nil {
		if real := r.tree.Real(text); real != "" && d.mask(real) == real {
			return real
		}
	}
	return text
}

// mayBeInOne says whether a text may stand in a check's address: a secret may not, by the rule of a step's, nor may what NthCase takes in none.
func (d *Desk) mayBeInOne(s string) bool { return d.mask(s) == s && !notAnAddress.MatchString(s) }

// besideNumber says whether a check on a number that the screens of t show would be found by a text the check does not hold: what a save would then
// send of the screen beside the check's own words.
func (d *Desk) besideNumber(t teststeps.Test) bool {
	for i := range t.Steps {
		r := d.after(t, i)
		if r == nil || r.tree == nil {
			continue
		}
		for _, n := range r.tree.Nodes {
			value := oneSpace(n.OwnName())
			if value == "" || holdsAWord(value) || !strings.ContainsFunc(value, unicode.IsDigit) || d.mask(value) != value || !slices.Contains(r.tree.Showing(value, r.scale), n) {
				continue
			}
			if at, _, ok := d.address(r.tree.CheckAddress(n, value, d.mayBeInOne)); ok && len(unseenIn(r.tree.TextsIn(at), value)) > 0 {
				return true
			}
		}
	}
	return false
}

// ask is a line for each of the elements that show text, as elements would tell it, with an id of its own and the text it stands beside.
func (d *Desk) ask(r *reading, found []*screen.Node, text string, may func(string) bool) (lines []string) {
	list, letter := r.tree.Describe(r.scale, "", d.mask), d.nextLetter()
	if r.asked == nil {
		r.asked = map[string]*screen.Node{}
	}
	for i, n := range found {
		id := fmt.Sprint(letter, i+1)
		r.asked[id] = n
		line := list.LineOf(n, id, d.mask)
		if beside := r.tree.Beside(n, text, may); beside != "" {
			line += fmt.Sprintf(", beside %q", beside)
		}
		lines = append(lines, line)
	}
	return lines
}
