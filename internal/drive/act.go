package drive

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── ONE ACTION ───────────────────────────────────────────────────────────────────────────────────────────────────────
//
// See the screen AS IT IS NOW, find on it what is meant, do it, see what came of it, say so in a line or two, and keep it in the
// session log. An element is never touched from memory (internal/screen/same.go; glance.go says how a screen is known).

// The shapes of the words that go into a command line on the phone: an app's package name, and one of its screens.
var (
	appShape  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
	partShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]*/[A-Za-z0-9_.$]+$`)
)

// deed is one action under way.
type deed struct {
	p      *phone
	tool   string
	args   map[string]any
	before *look
	after  *look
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
	px, py, ok := a.before.scale.ToPhone(*x, *y)
	if !ok {
		return sayf("%g,%g is outside %s's screen, whose picture is %dx%d.", *x, *y, name, a.before.scale.PictureW, a.before.scale.PictureH)
	}
	a.x, a.y, a.point, a.named = px, py, true, fmt.Sprintf("%g,%g", math.Round(*x), math.Round(*y))
	if a.before.tree != nil {
		l := a.before.tree.Describe(a.before.scale, "", d.mask)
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
	if a.before.tree == nil {
		return sayf("%s's elements could not be read again (%s), so %q could not be checked and nothing was touched. Call screen, then use x and y.", name, a.before.why, id)
	}
	was := list.Find(id)
	n := list.Still(was, a.before.tree)
	if n == nil {
		return sayf("The screen of %s has changed since %q was listed, so nothing was touched. Call elements again.", name, id)
	}
	x, y, covered := a.before.tree.Reach(n, a.before.scale)
	if covered {
		return sayf("%s is covered by something else on the screen, so nothing was touched. Scroll it into view, or use x and y.", list.Name(was))
	}
	a.node, a.meant, a.x, a.y, a.point, a.named = n, n, x, y, true, list.Name(was)
	return nil
}

// finish says what came of the action: did is what was done, as a sentence without its full stop, and after is the phone since.
func (d *Desk) finish(ctx context.Context, a *deed, did string, after *look, showElements bool) string {
	name := a.p.Name()
	a.after = after
	var lines []string
	line := did + " on " + name + "."
	changed, known := a.changed()
	switch {
	case after.locked:
		line += " The phone is now locked behind its code; ask the person to unlock it."
	case after.off:
		line += " The phone's screen is now off."
	case !known && after.moving:
		line += fmt.Sprintf(" What changed cannot be told: %s. Call elements to read it.", errMoving)
	case !known:
		line += fmt.Sprintf(" What changed could not be read: %s. Call screen to see it.", firstNonNil(after.why, a.before.why))
	case !changed:
		line += " Nothing on the screen changed."
	default:
		line += " The screen changed."
		if after.tree != nil && a.before.tree != nil {
			if fresh := after.tree.Describe(after.scale, "", d.mask).New(a.before.tree.Describe(a.before.scale, "", d.mask), newMost); len(fresh) > 0 {
				line += ` New: "` + strings.Join(fresh, `", "`) + `".`
			}
		}
	}
	lines = append(lines, line)

	was, moved := a.before.app, a.leftTheApp()
	if a.app != "" {
		was, moved = a.app, a.after.app != a.app && a.after.owner != a.app
	}
	died := ""
	if moved && was != "" && !after.locked && !after.off && a.tool != "press" && a.tool != "stop_app" {
		died = d.crashed(ctx, a.p, was, a.began)
	}
	front := d.front(after)
	switch {
	case died != "":
		lines = append(lines, fmt.Sprintf("%s crashed: %s Call logs for more.", was, fullStop(d.mask(clipped(died, 200)))))
	case front != "":
		lines = append(lines, front)
	case a.leftTheApp() && after.app != "":
		lines = append(lines, "In front now: "+after.app+".")
	}
	a.told = strings.Join(lines, " ")
	if showElements && after.tree != nil && !after.off && !after.locked {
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
	case a.before.tree != nil && a.after.tree != nil:
		return a.leftTheApp() || a.before.tree.Fingerprint() != a.after.tree.Fingerprint(), true
	case a.before.pic != "" && a.after.shown != "" && !a.after.moving:
		return a.leftTheApp() || a.before.pic != a.after.shown, true
	}
	return false, false
}

// leftTheApp says whether another app is in front since. The elements and the window may name it differently, so like is held to like.
func (a *deed) leftTheApp() bool {
	if a.before.tree != nil && a.after.tree != nil {
		return a.before.app != a.after.app
	}
	return a.before.owner != a.after.owner
}

func firstNonNil(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return errBlank
}

// list reads the elements of a look out, and makes their ids the good ones.
func (d *Desk) list(p *phone, l *look, find string) string {
	p.list = l.tree.Describe(l.scale, d.nextLetter(), d.mask)
	return p.list.Text(find, d.mask)
}

// ── THE TOUCHES THEMSELVES ───────────────────────────────────────────────────────────────────────────────────────────

func tapAt(x, y int) doing { return doing{line: fmt.Sprintf("input tap %d %d", x, y)} }

// longPressMs is how long a long press is held: Android's own is 500 ms, or up to 1,500 when a person asked for a longer one.
const longPressMs = 1600

func longPressAt(x, y int) doing {
	return doing{line: fmt.Sprintf("input swipe %d %d %d %d %d", x, y, x, y, longPressMs)}
}

// refusal is what a phone said instead of doing it, in words.
func (d *Desk) refusal(name, said string) error {
	// SOME MAKERS' PHONES REFUSE TOUCHES FROM A COMPUTER until a second switch is on, and say it with a SecurityException.
	if strings.Contains(said, "INJECT_EVENTS") || strings.Contains(said, "SecurityException") {
		return sayf(`%s does not let this computer touch it. Ask the person to turn on "USB debugging (Security settings)" in its Developer options, then try again.`, name)
	}
	first, _, _ := strings.Cut(said, "\n")
	return sayf("%s did not do it: %s", name, fullStop(d.mask(clipped(first, 200))))
}

// swipeMs is how long a scroll's finger takes. A list glides on after a quick finger: on a real phone one of 400 ms moved it by more than it
// shows, so that some of it was never seen, and it took longer to stand still than the slower finger takes altogether.
const swipeMs = 700

// toward is the way a person looks for more: "down" is what stands further down. THE FINGER GOES THE OTHER WAY, and the Recorder names a
// scroll by the finger. The two are two types, sessionlog.Finger the other, so that neither can stand where the other is meant.
type toward string

// finger is the way the finger moves to bring in what is that way.
func (t toward) finger() sessionlog.Finger {
	return map[toward]sessionlog.Finger{"down": "up", "up": "down", "left": "right", "right": "left"}[t]
}

func (t toward) sideways() bool { return t == "left" || t == "right" }

// scrollIn brings in more of what is shown in box. It keeps off the edges, where Android takes a swipe for one of its own.
func scrollIn(box screen.Box, t toward) (x1, y1 int, o doing) {
	cx, cy := box.Center()
	dx, dy := box.Width()*3/10, box.Height()*3/10
	x2, y2 := cx, cy
	x1, y1 = cx, cy
	switch t.finger() {
	case "up":
		y1, y2 = cy+dy, cy-dy
	case "down":
		y1, y2 = cy-dy, cy+dy
	case "left":
		x1, x2 = cx+dx, cx-dx
	case "right":
		x1, x2 = cx-dx, cx+dx
	}
	return x1, y1, doing{line: fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, swipeMs)}
}

// ── TYPING ───────────────────────────────────────────────────────────────────────────────────────────────────────────

// typeMost bounds one text: Android types it a key at a time.
const typeMost = 2000

// unTypable is the first character of text that Android's own keyboard command has no key for, 0 when there is none. `input text`
// presses the keys of a plain US keyboard, so a letter outside ASCII cannot be typed with adb alone; it would be dropped, or would end the
// command half way. It is refused before the first key.
func unTypable(text string) rune {
	for _, r := range text {
		if r < ' ' || r > '~' {
			return r
		}
	}
	return 0
}

// typing types text into the field that has the focus. The text goes to the phone on standard input, a line for each piece, so it is in
// no argument on this computer, and no shell reads it as anything but text. `input` writes a space for "%s", so a text that holds
// those two characters is typed in two pieces.
func typing(text string) doing {
	pieces := strings.Split(text, "%s")
	for i := range pieces {
		if i < len(pieces)-1 {
			pieces[i] += "%"
		}
		if i > 0 {
			pieces[i] = "s" + pieces[i]
		}
		pieces[i] = strings.ReplaceAll(pieces[i], " ", "%s")
	}
	return doing{keys: len(text), line: fmt.Sprintf(`i=0; while [ $i -lt %d ] && IFS= read -r t; do input text "$t" </dev/null || exit 1; i=$((i+1)); done`, len(pieces)),
		input: strings.Join(pieces, "\n") + "\n"}
}

// clearing deletes what is in the field: to its end, then a delete for each character. "" when there is nothing.
func clearing(n *screen.Node) string {
	long := len([]rune(n.Text))
	if long == 0 {
		return ""
	}
	return "input keyevent 123" + strings.Repeat(" 67", min(long, typeMost))
}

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
