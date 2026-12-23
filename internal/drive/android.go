package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── ANDROID, OVER ADB ────────────────────────────────────────────────────────────────────────────────────────────────
//
// adb, and nothing else: Android's own uiautomator reads the screen, `input` touches it, screencap photographs it. Nothing is installed on
// the phone, and nothing beyond adb is needed here. Every command goes through the agent's one guarded runner (android.Asker).
//
// This file is the driver and what it does to apps; android_look.go reads what a phone says of itself, android_glance.go knows a screen
// without reading it again, android_picture.go photographs it, and android_touch.go has the command lines that touch it.

// Android is the driver for Android phones and emulators.
type Android struct {
	Ask          android.Asker
	Probe        func(ctx context.Context) inventory.Outcome            // who is here, and what each one is
	StillOffered func(ctx context.Context, serial string) (bool, error) // the one quick question before each action
	Now          func() time.Time
	ReadAhead    bool                 // read the screen while the AI tool thinks (android_glance.go)
	Computer     func() android.Where // where adb's install step is read from; nil = this one. A TEST SEAM

	mu      sync.Mutex
	serials map[string]string // the serial of each phone found so far, by the id an AI tool is given for it
	hides   map[string]string // and that id, by every serial that names the phone
}

// droid is one Android phone in use.
type droid struct {
	on     *Android
	serial string

	seen     *look             // the last reading a picture proves
	two      string            // the window and the elements' app of the last reading, when they named two apps
	restless bool              // the last reading had none: something on the screen moves all the time
	bar      int               // one more than the bytes of its status bar, 0 while they are not known
	ahead    *ahead            // a reading under way
	opens    map[string]string // what each app's icon opens, once asked
	came     map[string]bool   // whether an app came with the phone, once asked
}

// The shapes of the words that go into a command line on the phone: an app's package name, and one of its screens.
var (
	appShape  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
	partShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.]*/[A-Za-z0-9_.$]+$`)
)

// ── THE DRIVER ───────────────────────────────────────────────────────────────────────────────────────────────────────

func (a *Android) Platform() string { return "Android" }

func (a *Android) Words(string) Words {
	return Words{AppID: "package name", Program: "adb", NoDevice: android.NoPhone,
		NotFound: "Plug it in with a USB cable and turn on USB debugging on it, then ask again.",
		Kind:     Phones}
}

func (a *Android) Devices(ctx context.Context) (inventory.Outcome, error) {
	o := a.Probe(ctx)
	if android.IsNotInstalled(o) {
		computer := android.ThisMachine
		if a.Computer != nil {
			computer = a.Computer
		}
		return o, trouble{android.NoAdbHere(computer())}
	}
	return a.named(o), nil
}

func (a *Android) StillHere(ctx context.Context, id string) (bool, error) {
	return a.StillOffered(ctx, a.serialOf(id))
}

func (a *Android) Unusable(u inventory.Unusable) (string, bool) {
	return u.ID + ": cannot be used yet. " + android.StateStep(u.State), true
}

// Owns is asked of a platform that stands beside another one, and Android stands first.
func (a *Android) Owns(string) bool { return false }

// ── WHAT A PHONE IS CALLED (ids.go) ──────────────────────────────────────────────────────────────────────────────────

var (
	// keepsItsID is an emulator, whose id is the port it stands on and says nothing about a person, and an id that is ours already.
	keepsItsID = regexp.MustCompile(`^(?:emulator-[0-9]{1,5}|android-[0-9a-f]{8})$`)
	// overWiFi is how adb names a phone it reached by Wireless debugging: with its serial in the middle.
	overWiFi = regexp.MustCompile(`^adb-(.+)-[A-Za-z0-9]+\._adb`)
)

func (a *Android) IDOf(name string) string {
	if keepsItsID.MatchString(name) {
		return name
	}
	return IDFor("android", name)
}

// named is what a probe found, each phone by the id an AI tool is given.
func (a *Android) named(o inventory.Outcome) inventory.Outcome {
	if !o.IsAnswered() {
		return o
	}
	ready, waiting := slices.Clone(o.Offerable()), slices.Clone(o.Unusable())
	leftOut, notes := slices.Clone(o.LeftOut()), slices.Clone(o.Notes())
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range ready {
		a.name(&ready[i].ID)
	}
	for i := range waiting {
		a.name(&waiting[i].ID)
	}
	for i := range leftOut {
		a.name(&leftOut[i].ID)
	}
	for i := range notes {
		a.name(&notes[i].Device.ID)
	}
	return inventory.WithNotes(inventory.WithLeftOut(inventory.AnsweredWithCaveat(o.Platform(), ready, waiting, o.Reason(), o.Remedy()), leftOut), notes)
}

// name puts the id an AI tool is given in the place of a serial, and remembers whose it is. Callers hold a.mu.
func (a *Android) name(serial *string) {
	if a.serials == nil {
		a.serials, a.hides = map[string]string{}, map[string]string{}
	}
	own, id := *serial, a.IDOf(*serial)
	a.serials[id], a.hides[own] = own, id
	if m := overWiFi.FindStringSubmatch(own); m != nil && a.hides[m[1]] == "" { // on the cable it has an id of its own
		a.hides[m[1]] = id
	}
	*serial = id
}

// serialOf is what adb and the claim on the whole computer know the phone by.
func (a *Android) serialOf(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if serial, ok := a.serials[id]; ok {
		return serial
	}
	return id
}

// Hold is hold for the ids an AI tool is given: a phone is claimed on the whole computer by its serial, as connect does.
func (a *Android) Hold(hold func(serial string) (release func(), err error)) func(id string) (func(), error) {
	return func(id string) (func(), error) { return hold(a.serialOf(id)) }
}

func (a *Android) Hide(text string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	serials := slices.Collect(maps.Keys(a.hides))
	slices.SortFunc(serials, func(x, y string) int { return cmp.Or(len(y)-len(x), strings.Compare(x, y)) }) // the longest first: one may hold another
	for _, serial := range serials {
		text = Hide(text, serial, a.hides[serial])
	}
	return text
}

func (a *Android) Logged(o inventory.Offerable) sessionlog.Device {
	return sessionlog.Device{ID: o.ID, Name: o.Name(), Android: o.OsVersion, Emulator: o.Emulator}
}

// Notice: nothing is done to a phone that the AI tool is not told of as it is done.
func (p *droid) Notice() *Notice { return nil }

func (a *Android) Open(o inventory.Offerable) Device { return a.open(o) }

func (a *Android) open(o inventory.Offerable) *droid { return &droid{on: a, serial: a.serialOf(o.ID)} }

func (a *Android) IsApp(app string) bool { return appShape.MatchString(app) }

// Installable: an app is installed from an .apk file.
func (a *Android) Installable(_, path string) (fs.FileInfo, error) {
	return InstallableFile(path, ".apk")
}

func (a *Android) Untypable(text string) rune { return unTypable(text) }

// Explain is an adb command that failed, in words, when it is known why.
func (a *Android) Explain(name string, err error) error {
	var no Refused
	if errors.As(err, &no) {
		// SOME MAKERS' PHONES REFUSE TOUCHES FROM A COMPUTER until a second switch is on, and say it with a SecurityException.
		if strings.Contains(no.Said, "INJECT_EVENTS") || strings.Contains(no.Said, "SecurityException") {
			return sayf(`%s does not let this computer touch it. Ask the person to turn on "USB debugging (Security settings)" in its Developer options, then try again.`, name)
		}
		return nil
	}
	if reason, remedy, ok := android.ServerRefusal(err, runtime.GOOS); ok {
		return sayf("%s: %s. %s", name, reason, remedy)
	}
	said := strings.ToLower(err.Error())
	if strings.Contains(said, "not found") && strings.Contains(said, "device") || strings.Contains(said, "no devices") || strings.Contains(said, "offline") {
		return ErrGone
	}
	if strings.Contains(said, "unauthorized") {
		return sayf("%s no longer allows this computer. Ask the person to unlock it and tap Allow, then call devices.", name)
	}
	return nil
}

// shell runs one command line on the phone and gives what it printed. Every word of the line is the agent's own, or one that
// was held to a shape first (appShape, partShape); a person's text goes by input, never in the line.
func (p *droid) shell(ctx context.Context, input, line string) (string, error) {
	return timed(ctx, "shell", func() (string, error) {
		out, err := p.on.Ask(ctx, android.Question{Args: []string{"-s", p.serial, "shell", line}, Input: input})
		return string(out), err
	})
}

// ── LOOKING AND TOUCHING, through the seam ───────────────────────────────────────────────────────────────────────────

// told is a look as the rest of the agent reads it. The whole of it goes along, and comes back to Do and Picture.
func (l *look) told() *Look {
	if l == nil {
		return nil
	}
	asks := l.asks
	return &Look{At: l.at, Off: l.off, Locked: l.locked, Scale: l.scale, App: l.app, Activity: l.activity, Owner: l.owner, Tree: l.tree, Why: l.why,
		Question: keepsLogin(l.tree), Panel: keepsLogin(l.tree), Shown: l.shown, Proof: l.pic, Moving: l.moving, Over: l.over(), Asks: &asks, Own: l}
}

// lookIn is the look a Look was made of.
func lookIn(l *Look) *look {
	if l == nil {
		return nil
	}
	own, _ := l.Own.(*look)
	return own
}

func (p *droid) Glimpse(ctx context.Context) (*Look, error) {
	out, err := p.shell(ctx, "", "wm size; dumpsys power | grep mWakefulness=; echo nth-trust; dumpsys trust | grep 'current):'; echo nth-screen")
	before, trust := lockApart(out)
	return parseFacts(facts{size: before, awake: before, trust: trust}, p.on.Now()).told(), err
}

func (p *droid) See(ctx context.Context, need Need) (*Look, error) {
	if need == NeedsAnew {
		l, _, err := p.look(ctx, doing{}, nil)
		return p.tells(ctx, l), err
	}
	l, err := p.see(ctx, need)
	return p.tells(ctx, l), err
}

// tells is told, once it is known whether the app in front is the one that asks for permissions. IT IS PART OF ANDROID, so it came with the phone: an app
// the person installed is never it, whatever that calls itself or its screens. So no list of makers is needed. The phone is asked which apps the
// person installed once for each app that may be it, and one that does not say is taken at its word: a real question is never left untold.
func (p *droid) tells(ctx context.Context, l *look) *Look {
	if l != nil && l.mayAsk() {
		came, known := p.came[l.app]
		if !known {
			_, installed, err := p.appsOn(ctx)
			if came = !installed[l.app]; err == nil {
				if p.came == nil {
					p.came = map[string]bool{}
				}
				p.came[l.app] = came
			}
		}
		l.asks = came
	}
	return l.told()
}

func (p *droid) Do(ctx context.Context, before *Look, act Act, elements bool) (*Look, bool, error) {
	o, err := p.doingOf(act)
	if err != nil {
		return nil, false, err
	}
	was := lookIn(before)
	if was == nil {
		was = &look{} // nothing is known of the screen before, so it is read afterwards
	}
	l, did, err := p.carry(ctx, was, o, elements)
	return p.tells(ctx, l), did, err
}

func (p *droid) Picture(ctx context.Context, shown *Look, again bool) (image.Image, bool, error) {
	l := lookIn(shown)
	if again {
		// A caret blinks, and the picture has the half of it the proven one has not. That one was seen a moment ago: a picture taken now is of
		// the same screen when it is that one, or when that one is there again right after it.
		if l.pic == "" || !l.blinks {
			return nil, false, nil
		}
		img, sum, err := p.photograph(ctx, l.bar)
		if err != nil {
			return nil, false, err
		}
		return img, sum == l.pic || p.eye().await(ctx, l.bar, l.pic, 1+blinkTries) == l.pic, nil
	}
	img, sum := l.photo, l.photoSum
	if img == nil {
		var err error
		if img, sum, err = p.photograph(ctx, l.bar); err != nil {
			return nil, false, err
		}
	}
	return img, l.pic != "" && sum == l.pic, nil
}

func (p *droid) InFront(l *Look) (what, title string) {
	if what, title = inFront(l.Tree, l.App); what == "" && l.Asks != nil && *l.Asks {
		return "Android is asking for a permission", titleOf(l.Tree, l.App)
	}
	return what, title
}

func (p *droid) KeyboardOpen(ctx context.Context) bool {
	out, _ := p.shell(ctx, "", "dumpsys input_method | grep mInputShown=")
	return strings.Contains(out, "mInputShown=true")
}

func (p *droid) Crashed(ctx context.Context, app string, since time.Time) string {
	if !appShape.MatchString(app) {
		return ""
	}
	out, err := p.shell(ctx, "", "date +%s; logcat -b crash -d -v epoch -t 200")
	if err != nil {
		return ""
	}
	return parseCrash(out, app, p.on.Now().Sub(since)+2*time.Second)
}

func (p *droid) Close() { p.settle() }

// ── APPS ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

// appsLine lists what has an icon, then what the person installed.
const appsLine = "cmd package query-activities --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER; echo nth-installed; pm list packages -3"

// appsOn is every app with an icon and the screen its icon opens, and which apps the person installed, those without an icon too.
func (p *droid) appsOn(ctx context.Context) (opens map[string]string, installed map[string]bool, err error) {
	out, err := p.shell(ctx, "", appsLine)
	if err != nil {
		return nil, nil, err
	}
	icons, own, _ := strings.Cut(out, "nth-installed")
	opens, installed = map[string]string{}, map[string]bool{}
	for _, line := range strings.Fields(icons) {
		if partShape.MatchString(line) {
			app, _, _ := strings.Cut(line, "/")
			if _, had := opens[app]; !had {
				opens[app] = line
			}
		}
	}
	for _, line := range strings.Fields(own) {
		if app, ok := strings.CutPrefix(line, "package:"); ok && appShape.MatchString(app) {
			installed[app] = true
		}
	}
	return opens, installed, nil
}

func (p *droid) Apps(ctx context.Context) ([]App, error) {
	opens, installed, err := p.appsOn(ctx)
	if err != nil {
		return nil, err
	}
	var apps []App
	for app := range opens {
		apps = append(apps, App{ID: app, Icon: true, Installed: installed[app]})
	}
	for app := range installed {
		if opens[app] == "" {
			apps = append(apps, App{ID: app, Installed: true})
		}
	}
	return apps, nil
}

// HasIcon asks a phone once what each app opens.
func (p *droid) HasIcon(ctx context.Context, app string) (bool, error) {
	if p.opens[app] == "" {
		opens, _, err := p.appsOn(ctx)
		if err != nil {
			return false, err
		}
		p.opens = opens
	}
	return p.opens[app] != "", nil
}

func (p *droid) AppsChanged() { p.opens, p.came = nil, nil }

func (p *droid) Install(ctx context.Context, path string) error {
	out, err := p.on.Ask(ctx, android.Question{Args: []string{"-s", p.serial, "install", "-r", path}})
	return came(string(out), err)
}

func (p *droid) Uninstall(ctx context.Context, app string) error {
	return came(p.shell(ctx, "", "pm uninstall "+app))
}

// came reads what Android's package manager said: Success, or Failure with its own word for why.
func came(out string, err error) error {
	if err != nil {
		return err
	}
	if strings.Contains(out, "Success") {
		return nil
	}
	last := strings.Fields(out)
	if len(last) == 0 {
		last = []string{"it", "gave", "no", "reason"}
	}
	return errors.New(strings.Join(last, " "))
}

// ── AN APP'S LOG ─────────────────────────────────────────────────────────────────────────────────────────────────────

func (p *droid) Log(ctx context.Context, app string, onlyErrors bool, most int) (lines []string, running bool, err error) {
	level := "V"
	if onlyErrors {
		level = "W"
	}
	line := fmt.Sprintf("p=$(pidof %s); if [ -n \"$p\" ]; then echo nth-running; logcat -d -v time -t %d --pid=${p%%%% *} '*:%s'; else echo nth-gone; logcat -b crash -d -v time -t 400; fi", app, most*5, level)
	out, err := p.on.Ask(ctx, android.Question{Args: []string{"-s", p.serial, "shell", line}, Max: 4 << 20})
	if err != nil {
		return nil, false, err
	}
	running = strings.Contains(string(out), "nth-running")
	return logLinesOf(string(out), app, running), running, nil
}

// logLinesOf is the log's lines without their date and process number; of a crash log, only the last crash of app.
func logLinesOf(out, app string, running bool) []string {
	var lines []string
	mine := false
	for _, raw := range strings.Split(out, "\n") {
		raw = strings.TrimRight(raw, "\r ")
		if raw == "" || strings.HasPrefix(raw, "nth-") || strings.HasPrefix(raw, "---------") {
			continue
		}
		line := raw
		// 12-18 23:05:12.345 E/AndroidRuntime( 1234): words  →  23:05:12 E/AndroidRuntime: words
		if f := strings.SplitN(raw, " ", 3); len(f) == 3 && len(f[1]) >= 8 && strings.Count(f[1], ":") == 2 {
			line = f[1][:8] + " " + f[2]
			if open := strings.Index(line, "("); open > 0 {
				if end := strings.Index(line[open:], ")"); end > 0 && strings.TrimSpace(strings.Trim(line[open:open+end], "( 0123456789")) == "" {
					line = strings.TrimRight(line[:open], " ") + line[open+end+1:]
				}
			}
		}
		if !running {
			if strings.Contains(line, "FATAL EXCEPTION") || strings.Contains(line, "*** ***") {
				mine = false
				lines = append(lines, line) // whose it is, the next lines say
				continue
			}
			if strings.Contains(line, "Process: "+app+",") || strings.Contains(line, ">>> "+app) {
				mine = true
				if n := len(lines); n > 1 {
					lines = lines[n-1:] // the last crash, from its first line
				}
			}
			if strings.Contains(line, "Process: ") && !mine {
				if n := len(lines); n > 0 {
					lines = lines[:n-1]
				}
				continue
			}
			if !mine {
				continue
			}
		}
		lines = append(lines, line)
	}
	if !running && !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, app) }) {
		return nil
	}
	return lines
}
