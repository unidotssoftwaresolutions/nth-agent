package drive

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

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
}

// Why a screen has no tree.
var (
	errMoving = errors.New("its screen never stops moving")
	errTaken  = errors.New("something else on this computer is reading its screen, an Appium test perhaps")
	errBlank  = errors.New("it gave no description of its screen")
)

// screenFile is where uiautomator writes the screen on the phone; it writes to a file and to nothing else on every version. It is
// removed in the same command line that made it.
const screenFile = "/data/local/tmp/nth-agent-screen.xml"

// lookLine is everything one look reads, in one command line: an adb command costs a process and two questions of the kernel, so
// five of them would cost five. uiautomator waits until the screen has been still for a second, so what an action began has
// mostly ended when it is read. The old file goes first: a dump that fails must not be read as the one before it.
const lookLine = "wm size; dumpsys power | grep mWakefulness=; dumpsys window | grep -E 'mCurrentFocus|mFocusedApp| cur=[0-9]'; " +
	"echo nth-trust; dumpsys trust | grep 'current):'; echo nth-screen; " +
	"rm -f " + screenFile + "; uiautomator dump " + screenFile + " 2>&1; cat " + screenFile + " 2>/dev/null; rm -f " + screenFile

// lookWithin bounds one look: uiautomator gives up by itself after ten seconds of a screen that moves.
const lookWithin = 25 * time.Second

var (
	sizeLine   = regexp.MustCompile(`(Physical|Override) size: (\d{2,5})x(\d{2,5})`)
	turnedLine = regexp.MustCompile(`\scur=(\d{2,5})x(\d{2,5})\s`) // the screen as it is turned now, the main display's first
	wakeLine   = regexp.MustCompile(`mWakefulness=(\w+)`)
	focusLine  = regexp.MustCompile(`mCurrentFocus=.*?\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
	frontLine  = regexp.MustCompile(`mFocusedApp=.*?\su\d+\s([A-Za-z0-9_.]+)/([A-Za-z0-9_.$]+)`)
)

func (d *Desk) look(ctx context.Context, p *phone) (*look, error) {
	ctx, stop := context.WithTimeout(ctx, lookWithin)
	defer stop()
	out, err := d.shell(ctx, p, "", lookLine)
	if ctx.Err() != nil {
		return nil, d.adbTrouble(p.Name(), context.DeadlineExceeded)
	}
	// A shell's exit code is its last command's, here a removal: what was read is judged by what is in it.
	if err != nil && !strings.Contains(out, "nth-screen") {
		return nil, d.adbTrouble(p.Name(), err)
	}
	return parseLook(out, d.Now()), nil
}

func parseLook(out string, at time.Time) *look {
	facts, rest, _ := strings.Cut(out, "nth-trust")
	trust, dump, _ := strings.Cut(rest, "nth-screen")
	l := &look{at: at}
	width, height := 0, 0
	for _, m := range sizeLine.FindAllStringSubmatch(facts, -1) { // an override comes after the physical size, and wins
		width, _ = strconv.Atoi(m[2])
		height, _ = strconv.Atoi(m[3])
	}
	turned := turnedLine.FindStringSubmatch(facts)
	if turned != nil {
		width, _ = strconv.Atoi(turned[1])
		height, _ = strconv.Atoi(turned[2])
	}
	if m := wakeLine.FindStringSubmatch(facts); m != nil {
		l.off = m[1] != "Awake"
	}
	if m := focusLine.FindStringSubmatch(facts); m != nil {
		l.app, l.activity = m[1], m[2]
	} else if m := frontLine.FindStringSubmatch(facts); m != nil {
		l.app, l.activity = m[1], m[2]
	}
	if now := android.ParseLockedNow(trust); now != nil {
		l.locked = *now
	}
	l.tree, l.why = screen.Parse(dump)
	if l.why != nil {
		switch said := strings.ToLower(dump); {
		case strings.Contains(said, "could not get idle state"):
			l.why = errMoving
		case strings.Contains(said, "already registered"), strings.Contains(said, "killed"):
			l.why = errTaken
		default:
			l.why = errBlank
		}
	} else {
		if turned == nil && l.tree.Rotation%2 == 1 && width < height {
			width, height = height, width
		}
		if app := l.tree.Package(); app != "" && app != l.app { // a dialog of another app's, over this one
			l.app, l.activity = app, ""
		}
	}
	l.scale = screen.ScaleOf(width, height)
	return l
}

// touchable says why a phone cannot be touched, or read, as it is now; nil when it can.
func (d *Desk) touchable(p *phone, l *look) error {
	switch {
	case l.locked:
		return locked(p.Name())
	case l.off && d.ReadOnly:
		return sayf("%s's screen is off. Ask the person to wake it, then try again.", p.Name())
	case l.off:
		return sayf(`%s's screen is off. Call press with key "wake", then try again.`, p.Name())
	}
	return nil
}

// unread is a look with no tree, in words, with what can still be done.
func (d *Desk) unread(p *phone, l *look) error {
	next := "Call screen to see it, and tap by x and y."
	if d.ReadOnly {
		next = "Call screen to see it."
	}
	if l.why == errTaken {
		next = "Ask the person to stop it, then try again."
	}
	return sayf("The elements of %s could not be read: %s. %s", p.Name(), l.why, next)
}

// ── WHAT IS IN FRONT, WHEN IT IS NOT THE APP ─────────────────────────────────────────────────────────────────────────
//
// Read from Android's own names, never from words on the screen, which are in the phone's language.

// front says what stands in front of the app, "" when the app does.
func (d *Desk) front(l *look) string {
	if l.tree == nil {
		return ""
	}
	has := func(id string) *screen.Node {
		for _, n := range l.tree.Nodes {
			if n.ResourceID == id {
				return n
			}
		}
		return nil
	}
	title := ""
	if n := has("android:id/alertTitle"); n != nil {
		title = n.OwnName()
	}
	if title == "" {
		for _, n := range l.tree.Nodes {
			if title = n.OwnName(); title != "" {
				break
			}
		}
	}
	if title != "" {
		title = `: "` + d.mask(clipped(strings.Join(strings.Fields(title), " "), 100)) + `"`
	}
	switch {
	case has("android:id/aerr_wait") != nil:
		return "An app has stopped responding, and Android is asking whether to wait" + title + "."
	case has("android:id/aerr_close") != nil, has("android:id/aerr_app_info") != nil, has("android:id/aerr_restart") != nil:
		return "An app has crashed, and Android is saying so" + title + "."
	case strings.HasSuffix(l.app, ".permissioncontroller"), strings.HasSuffix(l.app, ".packageinstaller"):
		return "Android is asking for a permission" + title + "."
	case l.app == "android":
		return "A system dialog is in front" + title + "."
	case l.app == "com.android.systemui":
		return "The phone's own screen is in front (its lock screen or notifications), not an app."
	}
	return ""
}

var (
	crashLine  = regexp.MustCompile(`^\s*(\d{9,11})\.\d+\s+\d+\s+\d+\s+\w\s+(\w+)\s*:\s?(.*)$`)
	nativeLine = regexp.MustCompile(`>>>\s*([A-Za-z0-9_.:]+)\s*<<<`)
)

// crashed says how app died since the action began, "" when it did not. Asked only when the app that was in front no longer is.
func (d *Desk) crashed(ctx context.Context, p *phone, app string, since time.Time) string {
	if !appShape.MatchString(app) {
		return ""
	}
	out, err := d.shell(ctx, p, "", "date +%s; logcat -b crash -d -v epoch -t 200")
	if err != nil {
		return ""
	}
	return parseCrash(out, app, d.Now().Sub(since)+2*time.Second)
}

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
