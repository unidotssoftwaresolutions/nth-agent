package drive

import (
	"cmp"
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── WHAT AN ANDROID PHONE SAYS OF ITSELF ─────────────────────────────────────────────────────────────────────────────

// look is a phone as it is at one moment: whether it can be touched, which app is in front, and what its screen says.
type look struct {
	at       time.Time
	off      bool // the screen is off, or shows a screen saver
	locked   bool // behind its code
	scale    screen.Scale
	app      string // the app in front
	activity string
	tree     *screen.Tree // nil when it could not be read,
	why      error        // …and why not

	// What android_glance.go knows a screen by.
	focus    string      // the window that has the focus, as Android names it
	owner    string      // the app that window belongs to, which the elements may say otherwise
	named    bool        // the window itself says so: many a dialog has only a title, and is told by the app under it
	came     bool        // another window had the focus when the elements began to be read
	under    string      // the app whose elements were read first, when a window came up meanwhile and the screen was read again
	settled  bool        // the window and the elements name two apps, as they did in the look before
	turned   bool        // the size above is the screen's as it is turned
	bar      int         // the bytes of the status bar in a picture
	shown    string      // the sum of the last picture taken, "" when none was
	pic      string      // the same, when it is proof of what is on the screen
	asks     bool        // the app in front is the one that asks a person for permissions
	provable bool        // a picture shows all that is on the screen
	moving   bool        // no two pictures of it were the same
	blinks   bool        // a caret may blink on it: a field has the focus
	photo    image.Image // the picture itself, when it was asked for,
	photoSum string      // …and its sum
}

// screenFile is where uiautomator writes the screen on the phone; it writes to a file and to nothing else on every version. It is
// removed in the same command line that made it.
const screenFile = "/data/local/tmp/nth-agent-screen.xml"

// keyWithin is what each key of a text adds to that: a phone presses them one after another, at about 20 ms each on the same phone, and a
// text may have typeMost of them.
const keyWithin = 200 * time.Millisecond

// facts is what every look says besides the elements: EACH ANSWER APART, so that none is read for another. A window's title is its app's to choose, and
// is in the answer about the windows alone. WAS: one text, in which a title was read as what the phone says of its lock or its size.
type facts struct {
	windows  string // askWindows
	awake    string // askAwake
	displays string // askLock, before the word of ours,
	trust    string // …and after it
	size     string // askSize, when the windows do not say how large the screen is
}

// lockApart cuts what askLock prints in two, at the line that is ours.
func lockApart(out string) (before, trust string) {
	lines := strings.Split(out, "\n")
	if at := slices.IndexFunc(lines, func(line string) bool { return strings.TrimRight(line, "\r") == "nth-trust" }); at >= 0 {
		return strings.Join(lines[:at], "\n"), strings.Join(lines[at+1:], "\n")
	}
	return out, ""
}

// Every line is known by how it begins: one that names a window holds a title further on.
var (
	sizeLine   = regexp.MustCompile(`(?m)^(Physical|Override) size: (\d{2,5})x(\d{2,5})`)
	turnedLine = regexp.MustCompile(`(?m)^\s*init=\d+x\d+ .*?\bcur=(\d{2,5})x(\d{2,5})\s`) // the screen as it is turned now, one line for each display
	wakeLine   = regexp.MustCompile(`(?m)^\s*mWakefulness=(\w+)`)
	focusLine  = regexp.MustCompile(`(?m)^\s*mCurrentFocus=\S+\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
	frontLine  = regexp.MustCompile(`(?m)^\s*mFocusedApp=.*?\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
)

// parseFacts reads what every look says besides the elements.
func parseFacts(f facts, at time.Time) *look {
	l := &look{at: at}
	l.scale, l.turned = f.scale()
	if m := wakeLine.FindStringSubmatch(f.awake); m != nil {
		l.off = m[1] != "Awake"
	}
	l.focus = strings.TrimSpace(focusWhole.FindString(f.windows))
	if m := focusLine.FindStringSubmatch(f.windows); m != nil {
		l.app, l.activity, l.named = m[1], m[2], true
	} else if m := frontLine.FindStringSubmatch(f.windows); m != nil {
		l.app, l.activity = m[1], m[2]
	}
	l.owner = l.app
	if now := android.ParseLockedNow(f.trust); now != nil {
		l.locked = *now
	}
	l.bar = barBytes(f.windows, l.scale)
	return l
}

// ofPhone is what `wm size` said, 0 and 0 when it was not asked or did not say.
func (f facts) ofPhone() (width, height int) {
	for _, m := range sizeLine.FindAllStringSubmatch(f.size, -1) { // an override comes after the physical size, and wins
		width, _ = strconv.Atoi(m[2])
		height, _ = strconv.Atoi(m[3])
	}
	return width, height
}

// turnedSizes is each size the windows' answer gives the screen, once.
func (f facts) turnedSizes() (sizes [][2]int) {
	for _, m := range turnedLine.FindAllStringSubmatch(f.windows, -1) {
		width, _ := strconv.Atoi(m[1])
		height, _ := strconv.Atoi(m[2])
		if one := [2]int{width, height}; !slices.Contains(sizes, one) {
			sizes = append(sizes, one)
		}
	}
	return sizes
}

// scale is the size of the screen, and whether it is said as the screen is turned now. ONE SIZE AMONG THE WINDOWS IS THE SCREEN'S. Where there are several,
// as with a second display, it is the one that has the phone's own size, one way round or the other; and when no single one has, the phone's own size
// is all that is known, not turned.
func (f facts) scale() (s screen.Scale, turned bool) {
	sizes := f.turnedSizes()
	width, height := f.ofPhone()
	if len(sizes) > 1 {
		sizes = slices.DeleteFunc(sizes, func(one [2]int) bool { return one != [2]int{width, height} && one != [2]int{height, width} })
	}
	if len(sizes) == 1 {
		return screen.ScaleOf(sizes[0][0], sizes[0][1]), true
	}
	return screen.ScaleOf(width, height), false
}

// parseLook is parseFacts with the elements, from what uiautomator said and wrote.
func parseLook(dump string, f facts, at time.Time) *look {
	l := parseFacts(f, at)
	l.tree, l.why = screen.Parse(dump)
	if l.why != nil {
		switch said := strings.ToLower(dump); {
		case strings.Contains(said, "could not get idle state"):
			l.why = ErrMoving
		case strings.Contains(said, "already registered"), strings.Contains(said, "killed"):
			l.why = ErrTaken
		default:
			l.why = ErrBlank
		}
		return l
	}
	if width, height := l.scale.Width, l.scale.Height; !l.turned && l.tree.Rotation%2 == 1 && width < height {
		l.scale = screen.ScaleOf(height, width)
	}
	if app := l.tree.Package(); packageShape.MatchString(app) && app != l.app { // a dialog of another app's, over this one
		l.app, l.activity = app, ""
	}
	return l
}

// apart says whether the window in front and the elements are of two apps, or may be: one came up while the elements were read, and what was read is then not
// what a finger would touch. An ordinary screen is never read again for this:
//   - A WINDOW THAT NAMES ITS APP names the elements' app too. One that names another is settled only once an earlier look saw the same two together: such a
//     screen shows two names for good, and can be used;
//   - A WINDOW WITH ONLY A TITLE names no app, and Android's own dialogs have one: a crash, or the question whether to keep a login. Their elements are the
//     package android's, and the phone names the app under them. Only one that came up during the reading, over elements of that app, and that no
//     picture proves to be what was read, is in doubt.
func (l *look) apart() bool {
	if l.tree == nil || l.off || l.locked {
		return false
	}
	if l.named {
		return l.owner != l.app && !l.settled
	}
	return l.came && l.owner == l.app && l.pic == ""
}

// twoApps is the window and the elements' app when that window names another one, "" when it does not.
func (l *look) twoApps() string {
	if l.tree == nil || !l.named || l.owner == l.app {
		return ""
	}
	return l.focus + "\n" + l.app
}

// over is what came in front of which app while the screen was read, in words; "" when nothing did, as far as can be told. It is said of the reading that
// was made again too, though that one is of what is in front now: whoever asked for a touch meant the screen before it.
func (l *look) over() string {
	under := l.under
	switch {
	case l.apart():
		under = cmp.Or(under, l.app)
	case under == "" || under == l.app:
		return ""
	}
	came := l.owner
	switch {
	case !l.named && l.app == "android":
		came = "a dialog of Android's own"
	case !l.named:
		came = "another window"
	case l.asks && l.owner == l.app:
		came += ", which asks for a permission,"
	}
	return came + " came in front of " + under
}

// ── WHAT IS IN FRONT, WHEN IT IS NOT THE APP ─────────────────────────────────────────────────────────────────────────
//
// Read from Android's own names, never from words on the screen, which are in the phone's language.

// inFront is what stands in front of the app and its title, both "" when the app does.
//
// ONLY WHAT IS DRAWN AS THE PACKAGE android IS ANDROID'S OWN DIALOG: no app can have that name, and any app can give an element the framework's ids. The title
// is that dialog's own words too, never those of an element of another package's.
func inFront(tree *screen.Tree, app string) (what, title string) {
	if tree == nil {
		return "", ""
	}
	const android = "android"
	has := func(id string) bool {
		return slices.ContainsFunc(tree.Nodes, func(n *screen.Node) bool { return n.Package == android && n.ResourceID == id })
	}
	switch {
	case has("android:id/aerr_wait"):
		return "An app has stopped responding, and Android is asking whether to wait", titleOf(tree, android)
	case has("android:id/aerr_close"), has("android:id/aerr_app_info"), has("android:id/aerr_restart"):
		return "An app has crashed, and Android is saying so", titleOf(tree, android)
	case app == android:
		return "A system dialog is in front", titleOf(tree, android)
	case app == "com.android.systemui":
		return "The phone's own screen is in front (its lock screen or notifications), not an app", ""
	}
	return "", ""
}

// keepsLogin says whether Android's own panel that offers to keep a login stands in front of the app, as it may after a sign-in: whoever keeps
// the logins, the autofill framework draws it, under its own ids and as the package android, whose name no app can have. An app that uses the
// framework's ids has them under its own package. NthCase closes the panel itself before a step, so a run of a test is never asked.
func keepsLogin(tree *screen.Tree) bool {
	return tree != nil && slices.ContainsFunc(tree.Nodes, func(n *screen.Node) bool {
		return n.Package == "android" && (n.ResourceID == "android:id/autofill_save" || strings.HasPrefix(n.ResourceID, "android:id/autofill_save_"))
	})
}

// titleOf is the title of the dialog a package has on the screen, else the first words it shows.
func titleOf(tree *screen.Tree, app string) (title string) {
	if tree == nil {
		return ""
	}
	for _, n := range tree.Nodes {
		if n.Package != app {
			continue
		}
		if n.ResourceID == "android:id/alertTitle" && n.OwnName() != "" {
			return n.OwnName()
		}
		title = cmp.Or(title, n.OwnName())
	}
	return title
}

// packageShape is every name a package can have, android's too, which has no dot. An element says itself which package it is of.
var packageShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)*$`)

// mayAsk says whether the app in front looks like the one that asks for permissions: by the end of its name, which Android's own has whoever publishes
// it, or by the name Android gives the screen that asks, which a maker's app of another name keeps.
func (l *look) mayAsk() bool {
	return teststeps.AsksPermission(l.app) || strings.HasSuffix(l.activity, ".GrantPermissionsActivity")
}

var (
	crashLine  = regexp.MustCompile(`^\s*(\d{9,11})\.\d+\s+\d+\s+\d+\s+\w\s+(\w+)\s*:\s?(.*)$`)
	nativeLine = regexp.MustCompile(`>>>\s*([A-Za-z0-9_.:]+)\s*<<<`)
)

// parseCrash reads the phone's crash log, which begins with the phone's own time, for a crash of app no older than within.
func parseCrash(out, app string, within time.Duration) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(out), "\n")
	now, err := strconv.ParseInt(strings.TrimSpace(first), 10, 64)
	if err != nil {
		return ""
	}
	how, next := "", false
	for _, line := range strings.Split(rest, "\n") {
		m := crashLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		at, _ := strconv.ParseInt(m[1], 10, 64)
		if time.Duration(now-at)*time.Second > within {
			continue
		}
		words := strings.TrimSpace(m[3])
		if next {
			how, next = words, false
			continue
		}
		if name, ok := strings.CutPrefix(words, "Process: "); ok && m[2] == "AndroidRuntime" {
			name, _, _ = strings.Cut(name, ",")
			next = strings.SplitN(name, ":", 2)[0] == app
		}
		if n := nativeLine.FindStringSubmatch(words); n != nil && strings.SplitN(n[1], ":", 2)[0] == app {
			how = "in its native code"
		}
	}
	return how
}
