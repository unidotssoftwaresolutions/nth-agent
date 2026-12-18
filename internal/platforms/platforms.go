// Package platforms is WHICH PHONES THIS COMPUTER IS FOR (AN_AGENT_ANYONE_CAN_SET_UP): Android, iPhone or both, and who
// decided it. Everything a person reads follows from it: a phone this computer is not for is one quiet line, and what it
// would need is never called missing.
package platforms

import (
	"fmt"
	"strings"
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

// Skips is the platforms the probes are not to ask about: the ones a decided computer is not for.
func (d Decision) Skips() map[inventory.Platform]bool {
	skip := map[inventory.Platform]bool{}
	if d.Decided() {
		for _, p := range All {
			if !d.For(p) {
				skip[p] = true
			}
		}
	}
	return skip
}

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
	case d.Decided():
		return Name(p) + ": not set up on this computer — only needed for " + Phones(p)
	}
	return Name(p) + ": not checked"
}

// OnlyIf is what is said of a check nothing has asked for yet.
func OnlyIf(p inventory.Platform) string { return "needed only if you test " + Phones(p) }
