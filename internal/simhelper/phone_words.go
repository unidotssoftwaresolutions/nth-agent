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
	// An iPhone that was asked before, or has just restarted, may not ask again: then the cable is what helps.
	notTrusted = &Step{Says: "This iPhone does not trust this Mac yet. Unlock it, tap Trust and enter its code. If it does not ask, pull the cable out and connect it again."}
	// notNoticed is an iPhone that trusts this Mac, which it showed by telling its name, while Apple's devicectl still has it as not paired. Apple's
	// tools look again when the iPhone is connected anew. Asking for Trust again would ask for what was done.
	notNoticed = &Step{Says: "This iPhone trusts this Mac, but Xcode has not noticed it yet. Keep the iPhone unlocked, pull the cable out and connect it again."}

	developerModeOff = &Step{Says: "Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts. After that, unlock it and confirm."}
	// noAccount asks for the account AND its certificate: Xcode may keep no team of a new account until it has made one, and its list of
	// teams is all that is read here. So this does not say that there is no account.
	noAccount = &Step{Says: "Apple lets only signed apps on an iPhone, and Xcode is not ready to sign one. In Xcode, open Settings > Apple Accounts (Accounts in an older Xcode) " +
		"and add your Apple account, if it is not there; a free one works. Choose it, press Manage Certificates, then + and Apple Development."}

	developerNotTrusted = &Step{Says: "Your iPhone wants to know that you trust yourself. On it, open Settings > General > VPN & Device Management, tap your Apple account and tap Trust."}
)

func tooOld(p Phone) error {
	return &Step{Says: p.first() + " has iOS " + p.IOS + ", and this needs iOS " + strconv.Itoa(lowestIOS) + " or later. Update it in Settings > General > Software Update, or use another iPhone."}
}

func isLocked(p Phone) error {
	return &Step{Says: p.first() + " is locked. Unlock it.", kind: ErrLocked}
}

// didNotStart is a helper that stopped twice. made is the iOS version this Mac's Xcode is made for. WITH AN OLDER XCODE, WHAT APPLE'S TEST RUNNER
// NEEDS CAN BE MISSING ON THE IPHONE, and no restart brings it: a newer Xcode does.
func didNotStart(p Phone, made string, err error) error {
	says := "The helper app stopped twice as it was starting on " + p.Called() + ". "
	const update = "pdate Xcode in the App Store and open it once."
	switch older, byFar := olderThan(made, p.IOS); {
	case byFar:
		says += "This Mac's Xcode is made for iOS " + made + ", and the iPhone has iOS " + p.IOS + ". U" + update
	case older:
		says += "Restart the iPhone. If you did that already, u" + update
	default:
		says += "Restart the iPhone."
	}
	return &Step{Says: says, Reason: err.Error()}
}

// needsPlatform is an Xcode without the part it builds for iPhones with, which it downloads apart from itself. ios is its name: "iOS 27.2".
func needsPlatform(ios string) error {
	return &Step{Says: "Your Xcode needs " + ios + " to build for an iPhone, and it is not downloaded yet. In Xcode, open Settings > Components and download " + ios + ". It is several GB."}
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
