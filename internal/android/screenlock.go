package android

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// A PHONE LOCKED BEHIND ITS CODE IS NOT OFFERED (A_PHONE_LOCKED_BEHIND_ITS_CODE).
//
// Most personal phones have a screen lock with a PIN, a pattern or a password. When such a phone locks while it is offered —
// the screen times out, somebody presses the power key, or a test's `lock` step locks it — every run placed on it stops before
// step 1, because nothing a run carries can enter the code; and the farm kept offering it, so every later run failed the same
// way. The farm's own rack node stopped doing this first; this is the same rule on a customer's machine, so their phones
// behave like the platform's.
//
// THE TWO FACTS, AND THE TWO READS THAT GIVE THEM. Both read-only; no code is ever tried, no key is ever pressed. Measured by
// the farm's rack node on 2026-12-17 on an Android 16 phone (open) and on fresh API 34 and API 36 emulators in every combination of no lock,
// swipe, PIN, password and pattern × unlocked, locked, screen off and inside the lock delay — reproduced here, not re-measured:
//
//   - LOCKED BEHIND A CODE RIGHT NOW: `dumpsys trust`, the current user's line (the one marked `(current):`), field
//     `deviceLocked=0|1`. It is the platform's own per-user device-locked state, the value behind the public
//     KeyguardManager.isDeviceLocked(): the lock screen is showing AND the lock is secure AND no trust agent holds it open. So
//     a swipe lock reads 0 even while showing, and a phone asleep inside its lock delay reads 0 until the delay ends. The
//     line's other words differ by Android version; the field does not. The line also quotes the user's own name, which is
//     never kept, logged or sent: only the one field after the marker is read.
//   - THE LOCK NEEDS A CODE: `dumpsys lock_settings`, the first `CredentialType:` line. NONE is no (no lock, or a swipe);
//     PIN, PATTERN, PASSWORD and PASSWORD_OR_PIN are yes; any other word, or no such line, is unknown.
//
// THE RULE (JudgeLock). Not offered exactly when the phone is not leased, reads locked, AND its lock reads as needing a code.
// deviceLocked=1 implies a code by the platform's own definition, so the second read is the cross-check: when the two disagree,
// or either cannot be read, the agent CANNOT TELL, and a phone the agent cannot tell about is offered exactly as before.
// "Cannot tell" never takes a phone out.
//
// NEVER WHILE THE PHONE IS LEASED: a run may lock it on purpose, and it owns the phone until the lease ends — its lock state
// is not even read (see Leased). The check applies again from the first tick after the lease is given back, and a phone a
// person unlocks is offered again on the next tick: no restart, no command.

// codeTypes are the words of `CredentialType:` that mean a code, each as the parts the platform joins with "_OR_": PIN,
// PATTERN, PASSWORD, and PASSWORD_OR_PIN. Exactly these four; any other word is one this agent does not know.
var codeTypes = [][]string{{"PIN"}, {"PATTERN"}, {"PASSWORD"}, {"PASSWORD", "PIN"}}

// meansACode says whether a CredentialType word is one of codeTypes.
func meansACode(word string) bool {
	parts := strings.Split(word, "_OR_")
	for _, code := range codeTypes {
		if slices.Equal(parts, code) {
			return true
		}
	}
	return false
}

// ParseLockedNow is the current user's deviceLocked in a `dumpsys trust` dump: true, false, or nil when the dump does not
// say it — empty, a service that is not there, a current user's line without the field, or two current users that disagree.
//
// Measured shapes (the name in quotes is the phone's user's own, and is never read):
//
//	API 34:            User "…" (id=0, flags=0x4c13) (current): trusted=0, trustManaged=0, deviceLocked=1, …
//	API 36, Android 16: User "…" (id=0, flags=0x4c13) (current): trustState=UNTRUSTED, trustManaged=0, deviceLocked=1, …
//
// The field is read only AFTER the line's LAST `(current):` — the marker the dump itself writes after the name — so a name
// that holds the marker or the field cannot be read as either.
func ParseLockedNow(trustDump string) *bool {
	var answer *bool
	for _, line := range strings.Split(trustDump, "\n") {
		at := strings.LastIndex(line, "(current):")
		if at < 0 {
			continue
		}
		value, ok := field(line[at+len("(current):"):], "deviceLocked")
		if !ok || (value != "0" && value != "1") {
			return nil // the current user's line, and it does not say
		}
		locked := value == "1"
		if answer != nil && *answer != locked {
			return nil // two current users that disagree: not an answer
		}
		answer = &locked
	}
	return answer
}

// field is the value of name in a `name=value, name=value` list: the characters after `name=` up to the next comma or space.
// The name must start the list or follow a comma or a space, so `xdeviceLocked=` is not `deviceLocked=`.
func field(list, name string) (string, bool) {
	key := name + "="
	for from := 0; ; {
		at := strings.Index(list[from:], key)
		if at < 0 {
			return "", false
		}
		at += from
		if at == 0 || list[at-1] == ' ' || list[at-1] == ',' {
			rest := list[at+len(key):]
			if end := strings.IndexAny(rest, ", \r"); end >= 0 {
				rest = rest[:end]
			}
			return rest, true
		}
		from = at + len(key)
	}
}

// ParseNeedsCode is whether the lock needs a code, from a `dumpsys lock_settings` dump: true for a PIN, a pattern or a
// password, false for NONE, nil when the dump has no `CredentialType:` line or its first one names a word this agent does not
// know. The first is the primary user's: the dump lists user 0 first, and every phone this agent offers is driven as user 0.
func ParseNeedsCode(lockSettingsDump string) *bool {
	for _, line := range strings.Split(lockSettingsDump, "\n") {
		word, ok := strings.CutPrefix(strings.TrimSpace(line), "CredentialType:")
		if !ok {
			continue
		}
		word = strings.TrimSpace(word)
		switch {
		case word == "NONE":
			no := false
			return &no
		case meansACode(word):
			yes := true
			return &yes
		default:
			return nil
		}
	}
	return nil
}

// LockVerdict is what JudgeLock decided about one phone this tick.
type LockVerdict int

const (
	// LockOffered: the phone is not locked behind a code — open, asleep inside its lock delay, or behind a swipe.
	LockOffered LockVerdict = iota
	// LockedBehindCode: it is locked, and its lock needs a code. Not offered.
	LockedBehindCode
	// LockCannotTell: a read is missing, or the two disagree. Offered as before, and said once.
	LockCannotTell
	// LockNotJudged: it is leased. The run owns it, locked or not.
	LockNotJudged
)

// JudgeLock is THE DECISION, whole: locked now × needs a code × leased, each read true, false or nil (could not tell).
//
//	locked  needs a code  leased  verdict
//	1       yes           no      not offered (LockedBehindCode)
//	0       any           no      offered (open, asleep in the lock delay, or a swipe lock)
//	1       no / unknown  no      cannot tell: offered, said once
//	unknown any           no      cannot tell: offered, said once
//	any     any           yes     not judged
func JudgeLock(lockedNow, needsCode *bool, leased bool) LockVerdict {
	switch {
	case leased:
		return LockNotJudged
	case lockedNow == nil:
		return LockCannotTell
	case !*lockedNow:
		return LockOffered
	case needsCode != nil && *needsCode:
		return LockedBehindCode
	default:
		return LockCannotTell
	}
}

// LockedReason is the sentence about one phone locked behind its code, naming it as the agent names it everywhere
// (inventory.Offerable.Name). The agent's console says it once, `devices` lists it, and the platform outcome carries it to
// the farm (farm.BuildReport).
func LockedReason(name string) string {
	return name + " is locked, and its lock needs a code a test cannot enter, so it is not offered."
}

// LockedState is the same in a few words, for the devices table.
const LockedState = "locked behind its code"

// LockedWhy is why that matters, for the person at this machine.
const LockedWhy = "A run placed on it would stop before its first step."

// LockedRemedy is what a person does about it.
const LockedRemedy = "Unlock it on the phone; the agent offers it again within a few seconds."

// cannotTell is the note about a phone whose lock the agent could not judge: which read did not settle it, in words, and
// never what either dump said.
func cannotTell(name string, lockedNow, needsCode *bool) string {
	why := "whether it is locked could not be read"
	if lockedNow != nil {
		why = "it reads locked, and whether its lock needs a code could not be read"
		if needsCode != nil {
			why = "it reads locked, and its lock reads as needing no code"
		}
	}
	return fmt.Sprintf("the agent cannot tell whether %s is locked behind a code (%s), so it stays offered as before.", name, why)
}

// dumpsys is one read-only `dumpsys` of one service on one phone; "" when adb did not answer it, which every parser reads as
// "does not say".
func (p Probe) dumpsys(ctx context.Context, serial, service string) string {
	out, err := p.Run(ctx, "-s", serial, "shell", "dumpsys", service)
	if err != nil {
		return ""
	}
	return out
}

// withoutLockedPhones is offerable with every phone locked behind its code taken out, and a note about each phone it took out
// or could not judge. A leased phone is never judged, and its lock state is never read.
//
// A PHONE TAKEN OUT IS A NOTE, NOT A CAVEAT: the platform's caveat is what this probe could not establish, and this it did.
// The note says what and what to do; the connect loop says it once, `devices` lists the phone as attached and not offered,
// and the farm hears it on the platform outcome, where farm.BuildReport puts it.
func (p Probe) withoutLockedPhones(ctx context.Context, offerable []inventory.Offerable) (kept []inventory.Offerable, notes []inventory.DeviceNote) {
	kept = make([]inventory.Offerable, 0, len(offerable))
	for _, d := range offerable {
		leased := leasedIn(ctx, d.ID)
		var lockedNow *bool
		if !leased {
			lockedNow = ParseLockedNow(p.dumpsys(ctx, d.ID, "trust"))
		}
		switch JudgeLock(lockedNow, d.LockNeedsCode, leased) {
		case LockedBehindCode:
			notes = append(notes, inventory.DeviceNote{Device: d, State: LockedState, What: LockedReason(d.Name()), Why: LockedWhy, Do: LockedRemedy})
			continue
		case LockCannotTell:
			notes = append(notes, inventory.DeviceNote{Device: d, What: cannotTell(d.Name(), lockedNow, d.LockNeedsCode)})
		}
		kept = append(kept, d)
	}
	return kept, notes
}

// ── WHICH PHONES ARE LEASED ─────────────────────────────────────────────────────────────────────────────────────────────

type leasedKey struct{}

// Leased is ctx carrying which of this machine's phones are in somebody's hands right now, as the one asking the probe knows
// it: the connect loop, from the farm's own list of this node's leases and the sessions its tunnel has seen (connect's
// leaseBook). A phone it names is never judged and its lock state is never read.
//
// A PROBE ASKED WITHOUT IT KNOWS OF NO LEASE, and judges every phone. That is the single-shot `devices` command, which offers
// nothing to anybody: what it says about a locked phone is a line on this machine's screen, and takes nothing away from a run.
func Leased(ctx context.Context, holds func(serial string) bool) context.Context {
	if holds == nil {
		return ctx
	}
	return context.WithValue(ctx, leasedKey{}, holds)
}

func leasedIn(ctx context.Context, serial string) bool {
	holds, _ := ctx.Value(leasedKey{}).(func(string) bool)
	return holds != nil && holds(serial)
}
