package drive

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── ONE ACTION ───────────────────────────────────────────────────────────────────────────────────────────────────────
//
// See the screen AS IT IS NOW, find on it what is meant, do it, see what came of it, say so in a line or two, and keep it in the
// session log. An element is never touched from memory (internal/screen/same.go).

// deed is one action under way.
type deed struct {
	p      *phone
	tool   string
	args   map[string]any
	before *Look
	after  *Look
	began  time.Time
	watch  *stopwatch
	meant  *screen.Node // the element an id named, as it is now
	node   *screen.Node // the element it is on
	x, y   int          // where, in the phone's pixels
	point  bool
	named  string // what the answer calls it
	step   *sessionlog.Step
	app    string // the app the action is about, when it names one
	said   string // the AI tool's own words for it
	told   string // the answer without the list that may follow it, for the log
	secret bool   // the text to type is a secret: the AI tool said so, or it is for a password field
	// touched says that the phone was asked to do something and may have done it, whatever came of the call.
	touched bool
}

// do does act on a's phone, and notes that it did.
func (a *deed) do(ctx context.Context, before *Look, act Act, elements bool) (after *Look, did bool, err error) {
	after, did, err = a.p.dev.Do(ctx, before, act, elements)
	var no Refused
	a.touched = a.touched || did || !errors.As(err, &no)
	return after, did, err
}

// aim sets where the action goes: at the element an id names, or at a point of the picture. required says that one must be given.
func (d *Desk) aim(a *deed, id string, x, y *float64) error {
	name := a.p.Name()
	switch {
	case id != "" && (x != nil || y != nil):
		return sayf("Give id, or x and y, not both.")
	case id != "":
		return d.aimAt(a, id)
	case x == nil || y == nil:
		return sayf("Say what to %s: an id from elements, or x and y in the pixels of the screen picture.", strings.ReplaceAll(a.tool, "_", "-"))
	}
	px, py, ok := a.before.Scale.ToPhone(*x, *y)
	if !ok {
		return sayf("%g,%g is outside %s's screen, whose picture is %dx%d.", *x, *y, name, a.before.Scale.PictureW, a.before.Scale.PictureH)
	}
	a.x, a.y, a.point, a.named = px, py, true, fmt.Sprintf("%g,%g", math.Round(*x), math.Round(*y))
	if a.before.Tree != nil {
		l := a.before.Tree.Describe(a.before.Scale, "", d.mask)
		if n := l.At(px, py); n != nil {
			a.node = n
			if called := l.Name(n); called != "" {
				a.named += " (" + called + ")"
			}
		}
	}
	return nil
}

// aimAt is aim at the element id names on the latest list.
func (d *Desk) aimAt(a *deed, id string) error {
	name := a.p.Name()
	list := a.p.list
	if list == nil || list.Find(id) == nil {
		return sayf("%q is not on the latest list of %s's elements, so nothing was touched. Call elements again.", clipped(id, 20), name)
	}
	if a.before.Tree == nil {
		return sayf("%s's elements could not be read again (%s), so %q could not be checked and nothing was touched. Call screen, then use x and y.", name, a.before.Why, id)
	}
	was := list.Find(id)
	n := list.Still(was, a.before.Tree)
	if n == nil {
		return sayf("The screen of %s has changed since %q was listed, so nothing was touched. Call elements again.", name, id)
	}
	x, y, covered := a.before.Tree.Reach(n, a.before.Scale)
	if covered {
		return sayf("%s is covered by something else on the screen, so nothing was touched. Scroll it into view, or use x and y.", list.Name(was))
	}
	a.node, a.meant, a.x, a.y, a.point, a.named = n, n, x, y, true, list.Name(was)
	return nil
}

// finish says what came of the action: did is what was done, as a sentence without its full stop, and after is the phone since.
func (d *Desk) finish(ctx context.Context, a *deed, did string, after *Look, showElements bool) string {
	name := a.p.Name()
	a.after = after
	var lines []string
	line := did + " on " + name + "."
	changed, known := a.changed()
	switch {
	case after.Locked:
		line += " The phone is now locked behind its code; ask the person to unlock it."
	case after.Off:
		line += " The phone's screen is now off."
	case !known && after.Moving:
		line += fmt.Sprintf(" What changed cannot be told: %s. Call elements to read it.", ErrMoving)
	case !known:
		line += fmt.Sprintf(" What changed could not be read: %s. Call screen to see it.", firstNonNil(after.Why, a.before.Why))
	case !changed:
		line += " Nothing on the screen changed."
	default:
		line += " The screen changed."
		if after.Tree != nil && a.before.Tree != nil {
			if fresh := after.Tree.Describe(after.Scale, "", d.mask).New(a.before.Tree.Describe(a.before.Scale, "", d.mask), newMost); len(fresh) > 0 {
				line += " New: " + strings.Join(fresh, ", ") + "."
			}
		}
	}
	lines = append(lines, line)

	was, moved := a.before.App, a.leftTheApp()
	if a.app != "" {
		was, moved = a.app, a.after.App != a.app && a.after.Owner != a.app
	}
	died := ""
	if moved && was != "" && !after.Locked && !after.Off && a.tool != "press" && a.tool != "stop_app" {
		died = a.p.dev.Crashed(ctx, was, a.began)
	}
	front := d.front(a.p, after)
	switch {
	case died != "":
		lines = append(lines, fmt.Sprintf("%s crashed: %s Call logs for more.", was, fullStop(d.mask(clipped(screen.Readable(died), 200)))))
	case front != "":
		lines = append(lines, front)
	default:
		if a.tool == "tap" && a.before.Panel && changed && after.Why == nil { // a screen that was not read has nothing in front of its app
			lines = append(lines, "That answered "+a.p.on.Platform()+"'s question. Go on: a test is not asked it, so test_steps leaves it out.")
		}
		if a.leftTheApp() && after.App != "" {
			lines = append(lines, "In front now: "+after.App+".")
		}
	}
	a.told = strings.Join(lines, " ")
	if showElements && after.Tree != nil && !after.Off && !after.Locked {
		lines = append(lines, d.list(a.p, after, ""))
	}
	return strings.Join(lines, "\n")
}

// newMost is the most new names an action's answer tells: enough to know the screen, or to read an error message on it.
const newMost = 4

// changed says whether the screen is another one after the action: by its elements when both were read, else by its picture.
func (a *deed) changed() (changed, known bool) {
	switch {
	case a.before == nil || a.after == nil:
		return false, false
	case a.before.Tree != nil && a.after.Tree != nil:
		return a.leftTheApp() || a.before.Tree.Fingerprint() != a.after.Tree.Fingerprint(), true
	case a.before.Proof != "" && a.after.Shown != "" && !a.after.Moving:
		return a.leftTheApp() || a.before.Proof != a.after.Shown, true
	}
	return false, false
}

// leftTheApp says whether another app is in front since. The elements and the window may name it differently, so like is held to like.
func (a *deed) leftTheApp() bool {
	if a.before.Tree != nil && a.after.Tree != nil {
		return a.before.App != a.after.App
	}
	return a.before.Owner != a.after.Owner
}

func firstNonNil(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return ErrBlank
}

// list reads the elements of a look out, and makes their ids the good ones.
func (d *Desk) list(p *phone, l *Look, find string) string {
	p.list = l.Tree.Describe(l.Scale, d.nextLetter(), d.mask)
	return p.list.Text(find, d.mask)
}

// ── A SCROLL ─────────────────────────────────────────────────────────────────────────────────────────────────────────

// toward is the way a person looks for more: "down" is what stands further down. THE FINGER GOES THE OTHER WAY, and the Recorder names a
// scroll by the finger. The two are two types, sessionlog.Finger the other, so that neither can stand where the other is meant.
type toward string

// finger is the way the finger moves to bring in what is that way.
func (t toward) finger() sessionlog.Finger {
	return map[toward]sessionlog.Finger{"down": "up", "up": "down", "left": "right", "right": "left"}[t]
}

func (t toward) sideways() bool { return t == "left" || t == "right" }

// scrollIn is the finger that brings in more of what is shown in box. It keeps off the edges, where a system takes a swipe for one of its own.
func scrollIn(box screen.Box, t toward) Act {
	x, y := box.Center()
	dx, dy := box.Width()*3/10, box.Height()*3/10
	swipe := Act{Deed: DeedSwipe, X: x, Y: y, ToX: x, ToY: y}
	switch t.finger() {
	case "up":
		swipe.Y, swipe.ToY = y+dy, y-dy
	case "down":
		swipe.Y, swipe.ToY = y-dy, y+dy
	case "left":
		swipe.X, swipe.ToX = x+dx, x-dx
	case "right":
		swipe.X, swipe.ToX = x-dx, x+dx
	}
	return swipe
}

// typeMost bounds one text: a device types it a key at a time.
const typeMost = 2000

// focusedField is the field that has the focus on a tree.
func focusedField(t *screen.Tree) *screen.Node {
	if t == nil {
		return nil
	}
	for _, n := range t.Fields() {
		if n.Focused {
			return n
		}
	}
	return nil
}
