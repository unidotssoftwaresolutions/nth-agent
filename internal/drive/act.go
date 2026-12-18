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
// Look, find what is meant on the screen AS IT IS NOW, do it, look again, say what came of it in a line or two, and keep it in
// the session log. An element is never touched from memory (internal/screen/same.go).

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
	node   *screen.Node // the element it is on, as it is now
	x, y   int          // where, in the phone's pixels
	point  bool
	named  string // what the answer calls it
	step   *sessionlog.Step
	app    string // the app the action is about, when it names one
	told   string // the answer without the list that may follow it, for the log
}

// begin looks at the phone and refuses one that cannot be touched.
func (d *Desk) begin(ctx context.Context, tool string, args map[string]any, p *phone) (*deed, error) {
	a := &deed{p: p, tool: tool, args: args, began: d.Now()}
	l, err := d.look(ctx, p)
	if err != nil {
		return a, err
	}
	a.before = l
	return a, d.touchable(p, l)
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
	a.node, a.x, a.y, a.point, a.named = n, x, y, true, list.Name(was)
	return nil
}

// finish looks again, and says what came of the action: did is what was done, as a sentence without its full stop.
func (d *Desk) finish(ctx context.Context, a *deed, did string, showElements bool) (string, error) {
	name := a.p.Name()
	after, err := d.look(ctx, a.p)
	if err != nil {
		return "", sayf("%s on %s, but the screen could not be read afterwards: %s", did, name, err)
	}
	a.after = after
	var lines []string
	line := did + " on " + name + "."
	changed, known := a.changed()
	switch {
	case after.locked:
		line += " The phone is now locked behind its code; ask the person to unlock it."
	case after.off:
		line += " The phone's screen is now off."
	case !known:
		line += fmt.Sprintf(" What changed could not be read: %s. Call screen to see it.", firstNonNil(after.why, a.before.why))
	case !changed:
		line += " Nothing in its elements changed."
	default:
		line += " The screen changed."
		if fresh := after.tree.Describe(after.scale, "", d.mask).New(a.before.tree.Describe(a.before.scale, "", d.mask), newMost); len(fresh) > 0 {
			line += ` New: "` + strings.Join(fresh, `", "`) + `".`
		}
	}
	lines = append(lines, line)

	was := a.before.app
	if a.app != "" {
		was = a.app
	}
	died := ""
	if after.app != was && was != "" && !after.locked && !after.off && a.tool != "press" && a.tool != "stop_app" {
		died = d.crashed(ctx, a.p, was, a.began)
	}
	front := d.front(after)
	switch {
	case died != "":
		lines = append(lines, fmt.Sprintf("%s crashed: %s Call logs for more.", was, fullStop(d.mask(clipped(died, 200)))))
	case front != "":
		lines = append(lines, front)
	case after.app != a.before.app && after.app != "":
		lines = append(lines, "In front now: "+after.app+".")
	}
	a.told = strings.Join(lines, " ")
	if showElements && after.tree != nil && !after.off && !after.locked {
		lines = append(lines, d.list(a.p, after, ""))
	}
	return strings.Join(lines, "\n"), nil
}

// newMost is the most new names an action's answer tells: enough to know the screen, or to read an error message on it.
const newMost = 4

// changed says whether the screen reads differently after the action, when both could be read.
func (a *deed) changed() (changed, known bool) {
	if a.before == nil || a.after == nil || a.before.tree == nil || a.after.tree == nil {
		return false, false
	}
	return a.before.app != a.after.app || a.before.tree.Fingerprint() != a.after.tree.Fingerprint(), true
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

func (d *Desk) tapAt(ctx context.Context, p *phone, x, y int) error {
	return d.run(ctx, p, "", fmt.Sprintf("input tap %d %d", x, y))
}

// longPressMs is how long a long press is held: Android's own is 500 ms, or up to 1,500 when a person asked for a longer one.
const longPressMs = 1600

func (d *Desk) longPressAt(ctx context.Context, p *phone, x, y int) error {
	return d.run(ctx, p, "", fmt.Sprintf("input swipe %d %d %d %d %d", x, y, x, y, longPressMs))
}

// run is a command that prints nothing when it works.
func (d *Desk) run(ctx context.Context, p *phone, input, line string) error {
	out, err := d.shell(ctx, p, input, line)
	if err != nil {
		return d.adbTrouble(p.Name(), err)
	}
	if said := strings.TrimSpace(out); strings.Contains(said, "Exception") || strings.HasPrefix(said, "Error") {
		// SOME MAKERS' PHONES REFUSE TOUCHES FROM A COMPUTER until a second switch is on, and say it with a SecurityException.
		if strings.Contains(said, "INJECT_EVENTS") || strings.Contains(said, "SecurityException") {
			return sayf(`%s does not let this computer touch it. Ask the person to turn on "USB debugging (Security settings)" in its Developer options, then try again.`, p.Name())
		}
		first, _, _ := strings.Cut(said, "\n")
		return sayf("%s did not do it: %s", p.Name(), fullStop(d.mask(clipped(first, 200))))
	}
	return nil
}

// swipeMs is how long a scroll's finger takes: slow enough that the list stops where the finger does, more or less.
const swipeMs = 400

// scrollIn moves what is shown in box, in the direction a reader wants to see more of. It keeps off the edges, where Android takes a
// swipe for one of its own.
func (d *Desk) scrollIn(ctx context.Context, p *phone, box screen.Box, reveal string) (x1, y1, x2, y2 int, err error) {
	cx, cy := box.Center()
	dx, dy := box.Width()*3/10, box.Height()*3/10
	x1, y1, x2, y2 = cx, cy, cx, cy
	switch reveal {
	case "down":
		y1, y2 = cy+dy, cy-dy
	case "up":
		y1, y2 = cy-dy, cy+dy
	case "right":
		x1, x2 = cx+dx, cx-dx
	case "left":
		x1, x2 = cx-dx, cx+dx
	}
	return x1, y1, x2, y2, d.run(ctx, p, "", fmt.Sprintf("input swipe %d %d %d %d %d", x1, y1, x2, y2, swipeMs))
}

// finger is the way the finger moves to reveal more in that direction, which is how the Recorder names a scroll.
var finger = map[string]string{"down": "up", "up": "down", "left": "right", "right": "left"}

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

// typeText types text into the field that has the focus. The text goes to the phone on standard input, a line for each piece, so it is in
// no argument on this computer, and no shell reads it as anything but text. `input` writes a space for "%s", so a text that holds
// those two characters is typed in two pieces.
func (d *Desk) typeText(ctx context.Context, p *phone, text string) error {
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
	line := fmt.Sprintf(`i=0; while [ $i -lt %d ] && IFS= read -r t; do input text "$t" </dev/null; i=$((i+1)); done`, len(pieces))
	return d.run(ctx, p, strings.Join(pieces, "\n")+"\n", line)
}

// clearField deletes what is in the field: to its end, then a delete for each character.
func (d *Desk) clearField(ctx context.Context, p *phone, n *screen.Node) error {
	long := len([]rune(n.Text))
	if long == 0 {
		return nil
	}
	return d.run(ctx, p, "", "input keyevent 123"+strings.Repeat(" 67", min(long, typeMost)))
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
