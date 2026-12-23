package drive

import (
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// ── WHAT A LOOK MEANS ────────────────────────────────────────────────────────────────────────────────────────────────

// AnswerWithin is how long the phone has for ONE answer. Past it the phone is not slow, it is stuck or gone, and the Desk asks which (trouble).
//
// The slowest answer of a mid-range phone is its elements: 2 to 3.5 s, and about 12 s on a screen that moves all the time, since the
// phone gives up by itself only after ten. Ten times that phone's 2.4 s still fits. It is not longer because some AI tools stop waiting for a
// call after sixty seconds, and then nobody would hear what is wrong.
//
// EACH ANSWER HAS IT TO ITSELF. WAS: 25 s for a whole reading, which is a dozen answers, so that a slow phone or a busy computer whose every
// answer came was said not to have answered.
const AnswerWithin = 45 * time.Second

// touchable says why a phone cannot be touched, or read, as it is now; nil when it can.
func (d *Desk) touchable(p *phone, l *Look) error {
	switch {
	case l.Locked:
		return locked(p.Name())
	case l.Off && d.ReadOnly:
		return sayf("%s's screen is off. Ask the person to wake it, then try again.", p.Name())
	case l.Off:
		return sayf(`%s's screen is off. Call press with key "wake", then try again.`, p.Name())
	}
	return nil
}

// same says why a screen in front of which another app's window has just come is not touched; nil when none has. did is what was not done: "touched".
func (d *Desk) same(p *phone, l *Look, did string) error {
	if l == nil || l.Over == "" {
		return nil
	}
	return sayf("On %s, %s while the screen was read, so nothing was %s. Call elements to see what is there now.", p.Name(), l.Over, did)
}

// unread is a look with no tree, in words, with what can still be done.
func (d *Desk) unread(p *phone, l *Look) error {
	next := "Call screen to see it, and tap by x and y."
	if d.ReadOnly {
		next = "Call screen to see it."
	}
	if l.Why == ErrTaken {
		next = "Ask the person to stop it, then try again."
	}
	return sayf("The elements of %s could not be read: %s. %s", p.Name(), l.Why, next)
}

// front says what stands in front of the app, "" when the app does.
func (d *Desk) front(p *phone, l *Look) string {
	what, title := p.dev.InFront(l)
	if what == "" {
		return ""
	}
	if title != "" {
		title = ": " + screen.Quoted(d.mask(title), 100)
	}
	return what + title + "."
}
