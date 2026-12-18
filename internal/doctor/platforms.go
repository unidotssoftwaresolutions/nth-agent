package doctor

import (
	"fmt"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// ── WHICH PHONES THIS COMPUTER IS FOR DECIDES WHAT IT NEEDS (AN_AGENT_ANYONE_CAN_SET_UP) ─────────────────────────────
//
// Once the customer said it (internal/platforms), their choice scopes every check: what Android needs is asked of a
// computer for Android phones with none attached yet, and what an iPhone needs is not asked there at all. Undecided, what
// is attached scopes them, as before — with one change: a probe that COULD NOT ASK no longer makes its platform needed. It
// used to, and so a Mac with one iPhone and no adb was told that 6 things stop runs on it, five of them Android's. "I could
// not ask" is still never read as "nothing is there": the checks run, and say they are needed only if you test that phone.

// inPlay says whether a platform's checks are asked here at all.
func (env Env) inPlay(p inventory.Platform, outcomes []inventory.Outcome) bool {
	if notHere(p, outcomes) != "" {
		return false
	}
	if env.Platforms.Beside(p) {
		return sawDevice(p, outcomes) // asked, and needed only if (scoped)
	}
	if env.Platforms.Decided() {
		return env.Platforms.For(p)
	}
	for _, o := range outcomes {
		if o.Platform() == p && (o.IsCouldNotAsk() || sawDevice(p, outcomes)) {
			return true
		}
	}
	return false
}

// sawDevice says whether a phone of p is attached (platforms.Attached).
func sawDevice(p inventory.Platform, outcomes []inventory.Outcome) bool {
	return platforms.Attached(p, outcomes)
}

// notHere is why this system cannot serve p at all ("needs a Mac"), or "".
func notHere(p inventory.Platform, outcomes []inventory.Outcome) string {
	for _, o := range outcomes {
		if o.Platform() == p && o.NotHereBecause() != "" {
			return o.NotHereBecause()
		}
	}
	return ""
}

// notSeen is why a platform's check is not asked here: this system cannot serve it (iPhones without a Mac), this computer is
// not for it, or no phone of it was seen.
func (env Env) notSeen(p inventory.Platform, outcomes []inventory.Outcome) string {
	if because := notHere(p, outcomes); because != "" {
		return "n/a on " + systemName(env.System) + ": " + platformName(p) + " " + because
	}
	if env.Platforms.Decided() {
		return platforms.Phones(p) + " are not tested on this computer"
	}
	return "no " + platformName(p) + " device was seen on this machine"
}

// systemName is a system as a person writes it.
func systemName(goos string) string {
	switch goos {
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return "this system"
}

// platformName is a platform as a person writes it.
func platformName(p inventory.Platform) string {
	if p == inventory.IOS {
		return "iOS"
	}
	return "Android"
}

// scoped is c, about platform p ("" = either), as it counts on this computer: asked for, needed only if, or not needed.
func scoped(env Env, p inventory.Platform, c Check, outcomes []inventory.Outcome) Check {
	c.Platform = p
	asked, maybe := false, false
	for _, each := range platforms.All {
		switch {
		case p != "" && p != each, notHere(each, outcomes) != "":
		case env.Platforms.Beside(each):
			maybe = maybe || sawDevice(each, outcomes)
		case env.Platforms.Decided():
			asked = asked || env.Platforms.For(each)
		case sawDevice(each, outcomes):
			asked = true
		default:
			maybe = true
		}
	}
	switch {
	case asked, c.State == NotRequired, c.State == Satisfied:
		return c
	case maybe && p != "":
		c.Advisory, c.OnlyIf = true, platforms.OnlyIf(p)
		return c
	case maybe:
		c.Advisory, c.OnlyIf = true, "needed only if you test phones attached to this computer"
		return c
	}
	c = Check{Name: c.Name, Need: c.Need, Platform: p, State: NotRequired, Detail: "no phone is tested on this computer"}
	if p != "" {
		c.Detail = env.notSeen(p, outcomes)
	}
	return c
}

// Readiness is one platform's answer.
type Readiness string

const (
	Ready         Readiness = "ready"
	NotReady      Readiness = "not-ready"     // Steps say what to do
	NotKnown      Readiness = "not-known"     // nothing is missing, and something could not be read
	OnlyIfYouTest Readiness = "only-if"       // nobody asked for it yet
	NotForThis    Readiness = "not-for-this"  // this computer is not for it
	NotOnThis     Readiness = "needs-another" // this system cannot serve it
)

// PlatformLine is one platform in one line.
type PlatformLine struct {
	Platform  inventory.Platform `json:"platform"`
	Readiness Readiness          `json:"readiness"`
	// Says is the line, without the platform's name in front.
	Says string `json:"says"`
}

func decidedBy(d platforms.Decision) platforms.By {
	if d.Decided() {
		return d.By
	}
	return platforms.Undecided
}

// platformLines is each platform's line, from the checks and the steps already made.
func platformLines(env Env, r Report, outcomes []inventory.Outcome) []PlatformLine {
	var lines []PlatformLine
	for _, p := range platforms.All {
		line := PlatformLine{Platform: p}
		quiet := strings.TrimPrefix(env.Platforms.Quiet(p, notHere(p, outcomes)), platforms.Name(p)+": ")
		steps := 0
		for _, s := range r.Steps {
			if s.about(p) {
				steps++
			}
		}
		unread := 0
		for _, c := range r.Checks {
			if (c.Platform == "" || c.Platform == p) && c.State == Unknown && !c.Advisory && !c.Later {
				unread++
			}
		}
		switch {
		case notHere(p, outcomes) != "":
			line.Readiness, line.Says = NotOnThis, quiet
		case env.Platforms.Beside(p) && sawDevice(p, outcomes):
			line.Readiness, line.Says = OnlyIfYouTest, "attached, and "+quiet
		case env.Platforms.Beside(p) && couldNotAsk(p, outcomes):
			line.Readiness, line.Says = NotForThis, env.Platforms.NotChecked()
		case env.Platforms.Decided() && !env.Platforms.For(p):
			line.Readiness, line.Says = NotForThis, quiet
		case !env.Platforms.Decided() && !sawDevice(p, outcomes):
			line.Readiness, line.Says = OnlyIfYouTest, "no phone attached — "+platforms.OnlyIf(p)
		case steps > 0:
			line.Readiness, line.Says = NotReady, "not ready — "+things(steps, "step")+" to go"
		case unread > 0:
			line.Readiness, line.Says = NotKnown, "nothing is missing, but "+things(unread, "check")+" could not be read"
		default:
			line.Readiness, line.Says = Ready, "ready — "+attached(p, outcomes)
		}
		lines = append(lines, line)
	}
	return lines
}

// attached is the phones of p that can run a test now, by name.
func attached(p inventory.Platform, outcomes []inventory.Outcome) string {
	var names []string
	for _, o := range outcomes {
		if o.Platform() != p {
			continue
		}
		for _, d := range o.Offerable() {
			names = append(names, d.Name())
		}
	}
	switch {
	case len(names) == 0:
		return "no phone is attached yet"
	case len(names) > 3:
		return fmt.Sprintf("%d phones attached", len(names))
	}
	return strings.Join(names, ", ") + " attached"
}

// couldNotAsk says whether p's phones could not be asked about.
func couldNotAsk(p inventory.Platform, outcomes []inventory.Outcome) bool {
	for _, o := range outcomes {
		if o.Platform() == p && o.IsCouldNotAsk() {
			return true
		}
	}
	return false
}

// things is a number and its noun, agreeing.
func things(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
