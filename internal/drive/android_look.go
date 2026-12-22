package drive

import (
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
	turned   bool        // the size above is the screen's as it is turned
	bar      int         // the bytes of the status bar in a picture
	shown    string      // the sum of the last picture taken, "" when none was
	pic      string      // the same, when it is proof of what is on the screen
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

var (
	sizeLine   = regexp.MustCompile(`(Physical|Override) size: (\d{2,5})x(\d{2,5})`)
	turnedLine = regexp.MustCompile(`\scur=(\d{2,5})x(\d{2,5})\s`) // the screen as it is turned now, the main display's first
	wakeLine   = regexp.MustCompile(`mWakefulness=(\w+)`)
	focusLine  = regexp.MustCompile(`mCurrentFocus=.*?\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
	frontLine  = regexp.MustCompile(`mFocusedApp=.*?\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
)

// parseFacts reads what every look says besides the elements.
func parseFacts(out string, at time.Time) *look {
	facts, trust, _ := strings.Cut(out, "nth-trust")
	l := &look{at: at, scale: scaleIn(facts), turned: turnedLine.MatchString(facts)}
	if m := wakeLine.FindStringSubmatch(facts); m != nil {
		l.off = m[1] != "Awake"
	}
	l.focus = focusWhole.FindString(facts)
	if m := focusLine.FindStringSubmatch(facts); m != nil {
		l.app, l.activity = m[1], m[2]
	} else if m := frontLine.FindStringSubmatch(facts); m != nil {
		l.app, l.activity = m[1], m[2]
	}
	l.owner = l.app
	if now := android.ParseLockedNow(trust); now != nil {
		l.locked = *now
	}
	l.bar = barBytes(facts, l.scale)
	return l
}

// scaleIn is the size of the screen in the facts.
func scaleIn(facts string) screen.Scale {
	width, height := 0, 0
	for _, m := range sizeLine.FindAllStringSubmatch(facts, -1) { // an override comes after the physical size, and wins
		width, _ = strconv.Atoi(m[2])
		height, _ = strconv.Atoi(m[3])
	}
	if m := turnedLine.FindStringSubmatch(facts); m != nil {
		width, _ = strconv.Atoi(m[1])
		height, _ = strconv.Atoi(m[2])
	}
	return screen.ScaleOf(width, height)
}

// parseLook is parseFacts with the elements, from what uiautomator said and wrote.
func parseLook(dump, facts string, at time.Time) *look {
	l := parseFacts(facts, at)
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
	if app := l.tree.Package(); app != "" && app != l.app { // a dialog of another app's, over this one
		l.app, l.activity = app, ""
	}
	return l
}

// ── WHAT IS IN FRONT, WHEN IT IS NOT THE APP ─────────────────────────────────────────────────────────────────────────
//
// Read from Android's own names, never from words on the screen, which are in the phone's language.

// inFront is what stands in front of the app and its title, both "" when the app does.
func inFront(tree *screen.Tree, app string) (what, title string) {
	if tree == nil {
		return "", ""
	}
	has := func(id string) *screen.Node {
		for _, n := range tree.Nodes {
			if n.ResourceID == id {
				return n
			}
		}
		return nil
	}
	if n := has("android:id/alertTitle"); n != nil {
		title = n.OwnName()
	}
	if title == "" {
		for _, n := range tree.Nodes {
			if title = n.OwnName(); title != "" {
				break
			}
		}
	}
	switch {
	case has("android:id/aerr_wait") != nil:
		return "An app has stopped responding, and Android is asking whether to wait", title
	case has("android:id/aerr_close") != nil, has("android:id/aerr_app_info") != nil, has("android:id/aerr_restart") != nil:
		return "An app has crashed, and Android is saying so", title
	case teststeps.AsksPermission(app):
		return "Android is asking for a permission", title
	case app == "android":
		return "A system dialog is in front", title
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
