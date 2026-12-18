// Package platforms is WHICH PHONES THIS COMPUTER IS FOR (AN_AGENT_ANYONE_CAN_SET_UP): Android, iPhone or both, and who
// decided it. Everything a person reads follows from it: a phone this computer is not for is one quiet line, and what it
// would need is never called missing.
package platforms

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// Flag stores the choice on doctor and connect. THE ONE HOME of its name.
const Flag = "--platforms"

// By is who decided.
type By string

const (
	// Undecided: nothing did. What is attached then says what is needed.
	Undecided By = "attached"
	// Skipped: --skip, for this run alone.
	Skipped By = "skip"
	// Told: the person's own answer, kept in the state folder.
	Told By = "you"
	// Farm: the farm said which phones this workspace tests, and nobody here chose (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS).
	Farm By = "farm"
	// System: this computer can serve only one of them.
	System By = "system"
)

// Decision is which platforms this computer is for. The zero value is undecided.
type Decision struct {
	By      By
	Android bool
	IOS     bool
}

// Decided says whether anything decided it.
func (d Decision) Decided() bool { return d.By != "" && d.By != Undecided }

// For says whether a DECIDED computer is for p.
func (d Decision) For(p inventory.Platform) bool {
	switch p {
	case inventory.Android:
		return d.Android
	case inventory.IOS:
		return d.IOS
	}
	return false
}

// Skips is the platforms the probes are not to ask about: the ones a computer is not for BY A PERSON'S WORD. The farm's word
// skips nothing: a phone that is attached is offered whatever the workspace tested last week.
func (d Decision) Skips() map[inventory.Platform]bool {
	skip := map[inventory.Platform]bool{}
	if d.Decided() && d.By != Farm {
		for _, p := range All {
			if !d.For(p) {
				skip[p] = true
			}
		}
	}
	return skip
}

// ── THE FARM'S WORD (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS) ───────────────────────────────────────────────────

// Heard is the farm's latest word on which phones this workspace tests, and when it said so. The zero value is none.
type Heard struct {
	Platforms []inventory.Platform `json:"platforms"`
	At        time.Time            `json:"heardAt"`
}

// GoodFor is how long the farm's word is believed without hearing it again: the farm forgets what it was told after as long.
const GoodFor = 7 * 24 * time.Hour

// Known says whether the word can be used at now: something was heard, not longer ago than GoodFor, and not in a future that a
// clock set back would make.
func (h Heard) Known(now time.Time) bool {
	age := now.Sub(h.At)
	return len(h.Platforms) > 0 && age <= GoodFor && age >= -time.Hour
}

// Decision is what this computer is for by the farm's word alone; undecided when there is none.
func (h Heard) Decision() Decision {
	d := Decision{By: Farm}
	for _, p := range h.Platforms {
		d.Android, d.IOS = d.Android || p == inventory.Android, d.IOS || p == inventory.IOS
	}
	if d.Word() == "" {
		return Decision{}
	}
	return d
}

// Differs says whether the farm's word names other phones than the ones a person chose here. The choice stands either way.
func (h Heard) Differs(d Decision) bool {
	said := h.Decision()
	return said.Decided() && d.By == Told && (said.Android != d.Android || said.IOS != d.IOS)
}

// Misses says whether the choice covers NONE of the phones the workspace tests, so no run of that workspace could ever use
// this computer. That is the one difference every screen says; any other is a detail.
func (h Heard) Misses(d Decision) bool {
	said := h.Decision()
	return h.Differs(d) && !(said.Android && d.Android) && !(said.IOS && d.IOS)
}

// Attached says whether a phone of p is on this computer: one to offer, one that cannot be used, or one withheld until a
// person does something about it.
func Attached(p inventory.Platform, outcomes []inventory.Outcome) bool {
	for _, o := range outcomes {
		if o.Platform() != p || !o.IsAnswered() {
			continue
		}
		if len(o.Offerable()) > 0 || len(o.Unusable()) > 0 {
			return true
		}
		for _, n := range o.Notes() {
			if n.Withheld() {
				return true
			}
		}
	}
	return false
}

// Beside says whether p is a platform the farm's word does not name. Its phones are still looked for and still offered when
// they are attached; what they need is asked of nobody, because nobody here tests them. A person's own choice has no such
// platform: there, a phone this computer is not for is not looked for at all.
func (d Decision) Beside(p inventory.Platform) bool { return d.By == Farm && !d.For(p) }

// All is every platform this agent knows, in the order every screen names them.
var All = []inventory.Platform{inventory.Android, inventory.IOS}

// Name is a platform as a customer says it.
func Name(p inventory.Platform) string {
	if p == inventory.IOS {
		return "iPhone"
	}
	return "Android"
}

// Phones is a platform's phones, in a sentence.
func Phones(p inventory.Platform) string {
	if p == inventory.IOS {
		return "iPhones"
	}
	return "Android phones"
}

// Phones is what a decided computer runs tests on, in a sentence.
func (d Decision) Phones() string {
	switch {
	case d.Android && d.IOS:
		return "Android phones and iPhones"
	case d.Android:
		return Phones(inventory.Android)
	case d.IOS:
		return Phones(inventory.IOS)
	}
	return "no phones of its own"
}

// Word is the choice as it is typed and kept: android, iphone or both.
func (d Decision) Word() string {
	switch {
	case d.Android && d.IOS:
		return "both"
	case d.IOS:
		return "iphone"
	case d.Android:
		return "android"
	}
	return ""
}

// Parse reads a choice as a person types it. The question's numbers are answers too.
func Parse(text string) (Decision, error) {
	d := Decision{By: Told}
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		switch word {
		case "1", "android":
			d.Android = true
		case "2", "iphone", "iphones", "ios":
			d.IOS = true
		case "3", "both":
			d.Android, d.IOS = true, true
		default:
			return Decision{}, fmt.Errorf("%q is not android, iphone or both", word)
		}
	}
	if d.Word() == "" {
		return Decision{}, fmt.Errorf("nothing was chosen: android, iphone or both")
	}
	return d, nil
}

// Quiet is the one line about a platform this computer is not for. notHere is why this system cannot serve it ("needs a
// Mac"), or "".
func (d Decision) Quiet(p inventory.Platform, notHere string) string {
	switch {
	case notHere != "":
		return Name(p) + ": " + notHere
	case d.By == Skipped:
		return Name(p) + ": skipped for this run (--skip)"
	case d.By == Farm:
		return Name(p) + ": not needed — your workspace tests " + d.Phones()
	case d.Decided():
		return Name(p) + ": not set up on this computer — only needed for " + Phones(p)
	}
	return Name(p) + ": not checked"
}

// NotChecked is what is said of a platform beside the farm's word that could not be asked about: unknown, and stopping
// nothing anybody tests here.
func (d Decision) NotChecked() string {
	return "could not be checked, and is not needed — your workspace tests " + d.Phones()
}

// OnlyIf is what is said of a check nothing has asked for yet.
func OnlyIf(p inventory.Platform) string { return "needed only if you test " + Phones(p) }
