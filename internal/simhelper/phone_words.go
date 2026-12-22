package simhelper

import (
	"errors"
	"strconv"
)

// ── WHAT A PERSON IS TOLD ABOUT THEIR IPHONE ─────────────────────────────────────────────────────────────────────────
//
// One thing at a time: a fact, and what to do about it, in words that need no knowledge of Xcode or of signing. A sentence ends before "Then
// run this again" or "Then ask again", which who says it adds.

// Step is one thing a person has to do before an AI tool can use their iPhone.
type Step struct {
	Says   string
	Reason string // what was seen, for who looks into it; "" when Says is all
	kind   error  // one of the two below, or nil
}

func (s *Step) Error() string { return s.Says }

func (s *Step) Unwrap() error { return s.kind }

var (
	// ErrLocked is every Step about an iPhone that is locked.
	ErrLocked = errors.New("the iPhone is locked")
	// ErrNoPhone is the Step for no iPhone at all.
	ErrNoPhone = errors.New("no iPhone is connected")
)

var (
	needsAMac   = &Step{Says: "Only a Mac can set up an iPhone. Do this on a Mac."}
	needsXcode  = &Step{Says: "This Mac needs Xcode, Apple's free program for making apps. Install it from the App Store and open it once."}
	xcodeWaits  = &Step{Says: "Xcode did not answer. Open it once and accept anything it asks."}
	needsAPhone = &Step{Says: "No iPhone is connected to this Mac. Connect yours with its cable and unlock it.", kind: ErrNoPhone}
	notTrusted  = &Step{Says: "This iPhone does not trust this Mac yet. Unlock it, tap Trust and enter its code."}

	developerModeOff = &Step{Says: "Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts."}
	noAccount        = &Step{Says: "Apple lets only signed apps on an iPhone, and Xcode has no Apple account to sign with. In Xcode, open Settings > Accounts and add yours; a free one works."}

	developerNotTrusted = &Step{Says: "Your iPhone wants to know that you trust yourself. On it, open Settings > General > VPN & Device Management, tap your Apple account and tap Trust."}
)

func tooOld(p Phone) error {
	return &Step{Says: p.first() + " has iOS " + p.IOS + ", and this needs iOS " + strconv.Itoa(lowestIOS) + " or later. Update it in Settings > General > Software Update, or use another iPhone."}
}

func isLocked(p Phone) error {
	return &Step{Says: p.first() + " is locked. Unlock it.", kind: ErrLocked}
}

func didNotStart(p Phone, err error) error {
	return &Step{Says: "The helper app stopped twice as it was starting on " + p.Called() + ". Restart the iPhone.", Reason: err.Error()}
}

// NotSetUp is an iPhone whose helper is not there, or not good any more: the one Step that a command does.
type NotSetUp struct{ Says string }

func (e *NotSetUp) Error() string { return e.Says }

func notSetUp(p Phone) error {
	return &NotSetUp{p.first() + " needs a small helper app first."}
}

func expired(p Phone) error {
	return &NotSetUp{"The helper app on " + p.Called() + " has expired. With a free Apple account that happens after 7 days."}
}

// NoAccount is the Step for an Xcode without an Apple account.
func NoAccount() error { return noAccount }

// NeedsAMac is every other computer.
func NeedsAMac() error { return needsAMac }
