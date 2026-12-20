package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// Instructions is what an AI tool is told once, before any tool. Codex reads the first 512 characters when it decides how to use a
// server, so it is no longer than that.
const Instructions = "Drives the Android phones and emulators attached to this computer. Call elements to read the screen: it costs least. " +
	"Call screen when you need to see it. Act by id from the latest elements list; when an id is refused, call elements again. " +
	"x and y are pixels of the screen picture, as are the boxes in elements (left,top,right,bottom). Set secret when you type a password. " +
	"It is the person's own phone: ask them before you buy, send, post or delete."

// arg is one argument of a tool.
type arg struct {
	name, kind, words string
	oneOf             []string
	needed            bool
	of                []arg // of an array: what each thing in it has
}

// The arguments several tools share.
var (
	argDevice = arg{name: "device", kind: "string", words: "Phone id from devices. Needed only when there are several."}
	argID     = arg{name: "id", kind: "string", words: "Element id from elements."}
	argX      = arg{name: "x", kind: "number", words: "With y, instead of id."}
	argY      = arg{name: "y", kind: "number"}
	argStep   = arg{name: "step", kind: "string", words: "This step in a few words, for the person's log."}
	argShow   = arg{name: "show_elements", kind: "boolean", words: "Also answer with the elements afterwards; saves a call."}
)

type tool struct {
	name, title, words string
	args               []arg
	looks, destroys    bool
	changesApps        bool // only with --allow-app-changes
	ofTouches          bool // it is about what was touched, so there is none of it with --read-only
	reaches            bool // it sends something off this computer
	do                 func(d *Desk, ctx context.Context, a given) mcp.Answer
}

// tools is every tool there is, in the order an AI tool is given them. THE ONE TABLE: what --read-only and --allow-app-changes leave out is
// absent from the list, not refused when it is called.
func tools() []tool {
	return []tool{
		{name: "devices", title: "List phones", looks: true, do: (*Desk).devices,
			words: "The phones and emulators you can use, and any attached one you cannot, with what to do about it."},
		{name: "elements", title: "Read the screen", looks: true, do: (*Desk).elements,
			words: "What is on the screen, a line each: id, role, \"name\", state, box. Act on a line by its id; a line without one is only words.",
			args:  []arg{{name: "find", kind: "string", words: "Only the lines that hold this."}, argDevice}},
		{name: "screen", title: "See the screen", looks: true, do: (*Desk).screen,
			words: "A picture of the screen. Password fields are painted over.", args: []arg{argDevice}},
		{name: "tap", title: "Tap", do: (*Desk).tap, words: "Tap an element or a point.",
			args: []arg{argID, argX, argY, argStep, argShow, argDevice}},
		{name: "long_press", title: "Long-press", do: (*Desk).longPress, words: "Press and hold an element or a point.",
			args: []arg{argID, argX, argY, argStep, argShow, argDevice}},
		{name: "type", title: "Type", do: (*Desk).typeInto, words: "Type into a field, or into the one that has the focus. Plain English keyboard characters only.",
			args: []arg{{name: "text", kind: "string", needed: true}, argID,
				{name: "clear", kind: "boolean", words: "Empty the field first."},
				{name: "enter", kind: "boolean", words: "Press enter afterwards."},
				{name: "secret", kind: "boolean", words: "A password or a code: never shown or logged."}, argStep, argShow, argDevice}},
		{name: "scroll", title: "Scroll", do: (*Desk).scroll, words: "Show more in one direction: of a list by its id, or of the screen.",
			args: []arg{{name: "direction", kind: "string", oneOf: []string{"down", "up", "right", "left"}, needed: true, words: "Where what you want to see is."},
				argID, argStep, argShow, argDevice}},
		{name: "press", title: "Press a key", do: (*Desk).press, words: "Press a key of the phone. wake turns its screen on.",
			args: []arg{{name: "key", kind: "string", oneOf: keyNames(), needed: true}, argStep, argShow, argDevice}},
		{name: "apps", title: "List apps", looks: true, do: (*Desk).apps, words: "The apps the person installed, by package name.",
			args: []arg{{name: "find", kind: "string", words: "Only packages that hold this, the phone's own included."}, argDevice}},
		{name: "open_app", title: "Open an app", do: (*Desk).openApp, words: "Open an app, as its icon does.",
			args: []arg{{name: "app", kind: "string", needed: true, words: "Package name from apps."}, argStep, argShow, argDevice}},
		{name: "stop_app", title: "Stop an app", do: (*Desk).stopApp, words: "Close an app and all it is doing. Its data stays.",
			args: []arg{{name: "app", kind: "string", needed: true, words: "Package name."}, argStep, argDevice}},
		{name: "logs", title: "Read an app's log", looks: true, do: (*Desk).logs, words: "The newest log lines of one app, or of its last crash.",
			args: []arg{{name: "app", kind: "string", needed: true, words: "Package name."}, {name: "errors", kind: "boolean", words: "Only warnings and errors."},
				{name: "lines", kind: "integer", words: "How many, up to 200. 40 unless said."}, argDevice}},
		{name: "test_steps", title: "See the steps as a test", looks: true, ofTouches: true, do: (*Desk).testSteps,
			words: "The steps save_test would save, and what is left out. Sends nothing. For a clean test: stop the app, open it, do the steps once, then call this.",
			args: []arg{{name: "from", kind: "integer", words: "First step number. Left out: where the app was last opened."},
				{name: "to", kind: "integer", words: "Last step number."}}},
		{name: "save_test", title: "Save the steps as a test", ofTouches: true, reaches: true, do: (*Desk).saveTest,
			words: "Save the steps as a test in the person's NthCase workspace. Ask them first: it sends the steps and the text typed, never a picture or a password. Needs an account; the answer gives the link.",
			args: []arg{{name: "name", kind: "string", needed: true, words: "What the test is called."},
				{name: "from", kind: "integer", words: "As in test_steps."}, {name: "to", kind: "integer"},
				{name: "checks", kind: "array", words: "What to check, each with shows or check.", of: []arg{
					{name: "after", kind: "integer", words: "Step number. Left out: the last step."},
					{name: "shows", kind: "string", words: "Exact text the screen shows. Prefer this."},
					{name: "check", kind: "string", words: "Anything else, in words."}}},
				{name: "secrets", kind: "array", words: "Which saved login a step typed. Ask the person for its name, never for the password.", of: []arg{
					{name: "step", kind: "integer", needed: true}, {name: "login", kind: "string", needed: true, words: "Such as Login.password."}}},
				{name: "app", kind: "string", words: "Only when the answer asks which one."}}},
		{name: "install", title: "Install an app", changesApps: true, destroys: true, do: (*Desk).install, words: "Install an .apk file from this computer, over an older one if there is one.",
			args: []arg{{name: "path", kind: "string", needed: true, words: "Its full path."}, argStep, argDevice}},
		{name: "uninstall", title: "Uninstall an app", changesApps: true, destroys: true, do: (*Desk).uninstall, words: "Remove an app the person installed, and its data.",
			args: []arg{{name: "app", kind: "string", needed: true, words: "Package name."}, argStep, argDevice}},
		{name: "clear_data", title: "Clear an app's data", changesApps: true, destroys: true, do: (*Desk).clearData, words: "Delete all data of an app the person installed, as if it were new.",
			args: []arg{{name: "app", kind: "string", needed: true, words: "Package name."}, argStep, argDevice}},
	}
}

// Tools is the list this AI tool is given.
func (d *Desk) Tools() []mcp.Tool {
	var list []mcp.Tool
	for _, t := range tools() {
		if (d.ReadOnly && (!t.looks || t.ofTouches)) || (t.changesApps && !d.AppChanges) {
			continue
		}
		list = append(list, mcp.Tool{Name: t.name, Title: t.title, Description: t.words, Input: t.schema(), Looks: t.looks, Destroys: t.destroys, Reaches: t.reaches,
			Call: func(ctx context.Context, args map[string]any) mcp.Answer {
				g, err := t.read(args)
				if err != nil {
					return failed(err)
				}
				d.mu.Lock()
				defer d.mu.Unlock()
				return t.do(d, ctx, g)
			}})
	}
	return list
}

func (t tool) schema() json.RawMessage { return schemaOf(t.args) }

func schemaOf(args []arg) json.RawMessage {
	props := make([]string, len(args))
	needed := []string{}
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for i, a := range args {
		p := quote(a.name) + `:{"type":` + quote(a.kind)
		if len(a.oneOf) > 0 {
			b, _ := json.Marshal(a.oneOf)
			p += `,"enum":` + string(b)
		}
		if a.of != nil {
			p += `,"items":` + string(schemaOf(a.of))
		}
		if a.words != "" {
			p += `,"description":` + quote(a.words)
		}
		props[i] = p + "}"
		if a.needed {
			needed = append(needed, quote(a.name))
		}
	}
	s := `{"type":"object","properties":{` + strings.Join(props, ",") + `}`
	if len(needed) > 0 {
		s += `,"required":[` + strings.Join(needed, ",") + `]`
	}
	return json.RawMessage(s + `,"additionalProperties":false}`)
}

// given is the arguments of one call, each of its kind.
type given struct {
	tool string
	raw  map[string]any
}

func (g given) text(name string) string { s, _ := g.raw[name].(string); return s }
func (g given) yes(name string) bool    { b, _ := g.raw[name].(bool); return b }
func (g given) list(name string) []given {
	l, _ := g.raw[name].([]given)
	return l
}
func (g given) number(name string) *float64 {
	if n, ok := g.raw[name].(float64); ok {
		return &n
	}
	return nil
}

// read holds a call's arguments to the tool's own list. An argument left null is one that was not given.
func (t tool) read(args map[string]any) (given, error) {
	g := given{tool: t.name, raw: map[string]any{}}
	for name, v := range args {
		if v == nil {
			continue
		}
		i := slices.IndexFunc(t.args, func(a arg) bool { return a.name == name })
		if i < 0 {
			return g, sayf("%s has no argument %q. It takes: %s.", t.name, clipped(name, 40), t.takes())
		}
		a, fits := t.args[i], false
		switch v := v.(type) {
		case []any:
			if a.kind != "array" {
				break
			}
			list := make([]given, len(v)) // each thing in it is held to its own list, as a call is
			for i, one := range v {
				fields, ok := one.(map[string]any)
				if !ok {
					return g, sayf("%s: each of %s must be an object.", t.name, name)
				}
				var err error
				if list[i], err = (tool{name: t.name + ": " + name, args: a.of}).read(fields); err != nil {
					return g, err
				}
			}
			g.raw[name] = list
			continue
		case string:
			fits = a.kind == "string" && (len(a.oneOf) == 0 || slices.Contains(a.oneOf, v))
		case bool:
			fits = a.kind == "boolean"
		case float64:
			fits = a.kind == "number" || (a.kind == "integer" && v == float64(int(v)))
		}
		if !fits {
			must := "a " + a.kind
			switch a.kind {
			case "integer":
				must = "a whole number"
			case "array":
				must = "a list"
			}
			if len(a.oneOf) > 0 {
				must = "one of " + strings.Join(a.oneOf, ", ")
			}
			return g, sayf("%s: %s must be %s.", t.name, name, must)
		}
		g.raw[name] = v
	}
	for _, a := range t.args {
		if _, ok := g.raw[a.name]; a.needed && !ok {
			return g, sayf("%s needs %s.", t.name, a.name)
		}
	}
	return g, nil
}

func (t tool) takes() string {
	if len(t.args) == 0 {
		return "nothing"
	}
	names := make([]string, len(t.args))
	for i, a := range t.args {
		names[i] = a.name
	}
	return strings.Join(names, ", ")
}

// needs is what a tool has to know of the screen before it begins.
type needs int

const (
	needsNothing  needs = iota
	needsFacts          // whether it can be touched, and which app is in front
	needsElements       // and what is on it
	needsPicture        // and the picture of it
)

// on is what every tool that needs a phone does: choose it, see it as far as the tool needs, do the work, and keep the record whatever
// came of it.
func (d *Desk) on(ctx context.Context, g given, need needs, work func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error)) mcp.Answer {
	if g.yes("secret") {
		d.remember(g.text("text")) // before anything can fail and quote it
	}
	a := &deed{tool: g.tool, args: g.raw, said: g.text("step"), began: d.Now(), watch: &stopwatch{}}
	ctx = timing(ctx, a.watch)
	var seen *look
	var unseen error
	see := func(p *phone) { seen, unseen = d.see(ctx, p, need) }
	if need == needsNothing {
		see = nil
	}
	var first *phone
	p, err := d.pick(ctx, g.text("device"), g.text("id"), func(p *phone) {
		if see != nil {
			first = p
			see(p)
		}
	})
	if err != nil {
		return d.refused(err)
	}
	a.p = p
	p.idle.Stop()
	defer d.keep(p)
	if see != nil && first != p { // claimed just now
		see(p)
	}
	ans, err := mcp.Answer{}, unseen
	if err == nil {
		if a.before = seen; seen != nil {
			err = d.touchable(p, seen)
		}
		if err == nil {
			ans, err = work(ctx, p, a)
		}
	}
	if err != nil {
		ans = d.refused(d.adbTrouble(ctx, p, err))
	}
	return d.keepRecord(a, ans)
}

// refused is a failure in words, without any secret it may quote: an argument that was refused is quoted back.
func (d *Desk) refused(err error) mcp.Answer { return failed(trouble{d.mask(err.Error())}) }

// act is on, for a tool that touches: touch says what is to be done on the phone and how that reads once it is, and what came of it is
// added.
func (d *Desk) act(ctx context.Context, g given, need needs, touch func(ctx context.Context, p *phone, a *deed) (did string, o doing, err error)) mcp.Answer {
	return d.on(ctx, g, need, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		did, o, err := touch(ctx, p, a)
		if err != nil {
			return mcp.Answer{}, err
		}
		show := g.yes("show_elements")
		after, done, err := d.carry(ctx, p, a.before, o, show)
		if err != nil && done {
			err = sayf("%s on %s, but the screen could not be read afterwards: %s", did, p.Name(), d.adbTrouble(ctx, p, err))
		}
		if err != nil {
			p.opens = nil // an app that does not open may be gone
			return mcp.Answer{}, err
		}
		return answer(d.finish(ctx, a, did, after, show)), nil
	})
}

// ── LOOKING ──────────────────────────────────────────────────────────────────────────────────────────────────────────

func (d *Desk) devices(ctx context.Context, _ given) mcp.Answer {
	phones, o, err := d.offered(ctx)
	if err != nil {
		return failed(err)
	}
	var lines []string
	for _, p := range phones {
		lines = append(lines, d.describe(ctx, p))
	}
	return answer(strings.Join(append(lines, d.notUsable(o)...), "\n"))
}

// notUsable is a line for each phone here that cannot be used, with the one thing to do about it; and, when there is no phone at all,
// what to do about that. The AI tool repeats it to the person, so it names nothing only this program knows.
func (d *Desk) notUsable(o inventory.Outcome) []string {
	var lines []string
	for _, n := range o.Notes() {
		if n.Withheld() && d.allowed(n.Device.ID) {
			lines = append(lines, fmt.Sprintf("%s: cannot be used, %s is %s. Ask the person to unlock it.", n.Device.ID, n.Device.Name(), n.State))
		}
	}
	for _, u := range o.Unusable() {
		if d.allowed(u.ID) {
			lines = append(lines, fmt.Sprintf("%s: cannot be used yet. %s", u.ID, android.StateStep(u.State)))
		}
	}
	for _, l := range o.LeftOut() {
		if d.allowed(l.ID) {
			lines = append(lines, fmt.Sprintf("%s: not offered, it is %s. The person can plug it in by cable, or start this server with %s.", l.ID, l.How, inventory.OfferUncabledFlag))
		}
	}
	for _, only := range d.Only {
		seen := slices.ContainsFunc(o.Offerable(), func(p inventory.Offerable) bool { return p.ID == only }) ||
			slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, only+":") })
		if !seen {
			lines = append(lines, only+": was not found, and this AI tool was set up for that phone alone. Plug it in with a USB cable and turn on USB debugging on it, then ask again.")
		}
	}
	if len(lines) == 0 && len(o.Offerable()) == 0 {
		lines = append(lines, android.NoPhone)
	}
	return lines
}

// describe is one phone in a line: id, name, Android version, screen, and whether it is ready to be touched.
func (d *Desk) describe(ctx context.Context, p inventory.Offerable) string {
	ctx, stop := context.WithTimeout(ctx, answerWithin)
	defer stop()
	out, err := d.shell(ctx, &phone{Offerable: p}, "", "wm size; dumpsys power | grep mWakefulness=; echo nth-trust; dumpsys trust | grep 'current):'; echo nth-screen")
	l := parseFacts(out, d.Now())
	words := p.ID + ": " + p.Name()
	if p.Emulator {
		words += " (emulator)"
	}
	if p.OsVersion != "" {
		words += ", Android " + p.OsVersion
	}
	if l.scale.Width > 0 {
		words += fmt.Sprintf(", %dx%d", l.scale.Width, l.scale.Height)
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded): // what it did not say is not "ready"
		return words + ", attached, but too slow to answer"
	case l.locked:
		return words + ", locked behind its code"
	case l.off:
		return words + ", screen off"
	}
	return words + ", ready"
}

func (d *Desk) elements(ctx context.Context, g given) mcp.Answer {
	return d.on(ctx, g, needsElements, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		l := a.before
		if l.tree == nil {
			return mcp.Answer{}, d.unread(p, l)
		}
		return answer(d.heading(p, l) + "\n" + d.list(p, l, g.text("find"))), nil
	})
}

// heading is whose screen this is, and what stands in front of the app.
func (d *Desk) heading(p *phone, l *look) string {
	words := fmt.Sprintf("%s, %s, %dx%d", p.Name(), l.app, l.scale.PictureW, l.scale.PictureH)
	if l.app == "" {
		words = fmt.Sprintf("%s, %dx%d", p.Name(), l.scale.PictureW, l.scale.PictureH)
	}
	if front := d.front(l); front != "" {
		words += "\n" + front
	}
	return words
}

// fieldInUse says whether the phone's keyboard is open.
func (d *Desk) keyboardOpen(ctx context.Context, p *phone) bool {
	out, _ := d.shell(ctx, p, "", "dumpsys input_method | grep mInputShown=")
	return strings.Contains(out, "mInputShown=true")
}

func (d *Desk) screen(ctx context.Context, g given) mcp.Answer {
	return d.on(ctx, g, needsPicture, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		l := a.before
		// WHERE THE FIELDS ARE COULD NOT BE READ. Android shows a password as dots by itself, but not when a person asked it to show the
		// letters. With the keyboard open somebody may be typing one, so no picture is sent.
		if l.tree == nil && (len(d.secrets) > 0 || d.keyboardOpen(ctx, p)) {
			return mcp.Answer{}, sayf("No picture of %s was sent: its elements could not be read (%s), so a password could not be painted over. Try again in a moment.", p.Name(), l.why)
		}
		img, sum := l.photo, l.photoSum
		if img == nil {
			var err error
			if img, sum, err = d.photograph(ctx, p, l.bar); err != nil {
				return mcp.Answer{}, err
			}
		}
		if b := img.Bounds(); (b.Dx() > b.Dy()) != (l.scale.Width > l.scale.Height) && b.Dx() != b.Dy() {
			return mcp.Answer{}, sayf("%s was being turned while it was photographed. Call screen again.", p.Name())
		}
		hide := d.private(l.tree)
		proven := l.pic != "" && sum == l.pic
		// A caret blinks, and the picture has the half of it the proven one has not. That one was seen a moment ago: a picture taken now is of
		// the same screen when it is that one, or when that one is there again right after it.
		if len(hide) > 0 && !proven && l.pic != "" && l.blinks {
			var err error
			if img, sum, err = d.photograph(ctx, p, l.bar); err != nil {
				return mcp.Answer{}, err
			}
			proven = sum == l.pic || d.eyeOn(p).await(ctx, l.bar, l.pic, 1+blinkTries) == l.pic
		}
		if len(hide) > 0 && !proven { // the screen may have moved between the reading and the picture: read it again
			again, _, err := d.look(ctx, p, doing{}, nil)
			if err != nil {
				return mcp.Answer{}, err
			}
			if again.tree == nil || again.app != l.app {
				return mcp.Answer{}, sayf("No picture of %s was sent: its screen changed while its password field was being painted over. Call screen again.", p.Name())
			}
			hide = append(hide, d.private(again.tree)...)
		}
		if l.scale.Width == 0 {
			l.scale = screen.ScaleOf(img.Bounds().Dx(), img.Bounds().Dy())
		}
		data, err := asJPEG(shrink(paint(img, hide, l.scale), l.scale.PictureW, l.scale.PictureH))
		if err != nil {
			return mcp.Answer{}, errPicture
		}
		words := d.heading(p, l)
		if l.tree == nil {
			words += "\nIts elements cannot be read: " + l.why.Error() + "."
		}
		return mcp.Answer{Content: []mcp.Content{{Type: "text", Text: words}, {Type: "image", Data: data, MimeType: "image/jpeg"}}}, nil
	})
}

// ── TOUCHING ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func (d *Desk) tap(ctx context.Context, g given) mcp.Answer {
	return d.act(ctx, g, needsElements, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		if err := d.aim(a, g.text("id"), g.number("x"), g.number("y")); err != nil {
			return "", doing{}, err
		}
		d.stepOf(a, "tap")
		return "Tapped " + a.named, tapAt(a.x, a.y), nil
	})
}

func (d *Desk) longPress(ctx context.Context, g given) mcp.Answer {
	return d.act(ctx, g, needsElements, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		if err := d.aim(a, g.text("id"), g.number("x"), g.number("y")); err != nil {
			return "", doing{}, err
		}
		d.stepOf(a, "longpress")
		return "Long-pressed " + a.named, longPressAt(a.x, a.y), nil
	})
}

func (d *Desk) typeInto(ctx context.Context, g given) mcp.Answer {
	text := g.text("text")
	return d.act(ctx, g, needsElements, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		switch r := unTypable(text); {
		case text == "":
			return "", doing{}, sayf("There is nothing to type: text is empty.")
		case len(text) > typeMost:
			return "", doing{}, sayf("text is longer than %d characters. Type it in parts.", typeMost)
		case r == '\n' || r == '\r' || r == '\t':
			return "", doing{}, sayf("text holds a line break or a tab, so nothing was typed. Type one line at a time, with enter set.")
		case r != 0 && g.yes("secret"):
			return "", doing{}, sayf("text holds a character that cannot be typed from a computer without installing a keyboard on the phone, so nothing was typed. Ask the person to type it on the phone.")
		case r != 0:
			return "", doing{}, sayf("%q cannot be typed from a computer without installing a keyboard on the phone, so nothing was typed. Use plain letters, or ask the person to type it on the phone.", r)
		}
		field, err := d.focusFor(ctx, g, a)
		if err != nil {
			return "", doing{}, err
		}
		secret := g.yes("secret")
		if field != nil && field.Password && !secret { // a password, whether or not the AI tool said so
			secret = true
			d.remember(text)
			a.args = withSecret(a.args)
		}
		into := "the focused field"
		if field != nil {
			a.x, a.y = field.Box.Center()
			a.point, a.meant, a.node = true, field, field
			l := a.before.tree.Describe(a.before.scale, "", d.mask)
			if called := l.Name(field); called != "" {
				into = called
			}
		}
		d.typedOf(a, text, secret)
		o := typing(text)
		if g.yes("clear") && field != nil {
			if empty := clearing(field); empty != "" {
				o.line, o.keys = empty+" && "+o.line, o.keys+len([]rune(field.Text))
			}
		}
		did := "Typed a secret into " + into
		if !secret {
			did = `Typed "` + d.mask(clipped(text, 60)) + `" into ` + into
		}
		if g.yes("enter") {
			did += " and pressed enter"
			o.line += " && input keyevent 66"
		}
		return did, o, nil
	})
}

func withSecret(args map[string]any) map[string]any {
	out := map[string]any{"secret": true}
	for k, v := range args {
		if k != "secret" {
			out[k] = v
		}
	}
	return out
}

// focusFor puts the focus in the field an id names, and makes sure it is there before a key is pressed: a text typed without
// the focus goes wherever the phone likes. With no id, some field must have the focus already.
func (d *Desk) focusFor(ctx context.Context, g given, a *deed) (*screen.Node, error) {
	name := a.p.Name()
	id := g.text("id")
	if id == "" {
		if f := focusedField(a.before.tree); f != nil {
			return f, nil
		}
		if d.keyboardOpen(ctx, a.p) { // an app that draws its own fields
			return nil, nil
		}
		return nil, sayf("No field on %s has the focus, so nothing was typed. Give the id of a field from elements.", name)
	}
	if err := d.aimAt(a, id); err != nil {
		return nil, err
	}
	if !a.node.Editable() {
		return nil, sayf("%s is not a field, so nothing was typed. Give the id of a field, or tap it first and leave id out.", a.named)
	}
	if a.node.Focused {
		return a.node, nil
	}
	list, was := a.p.list, a.p.list.Find(id)
	now, _, err := d.look(ctx, a.p, tapAt(a.x, a.y), nil)
	if err != nil {
		return nil, err
	}
	if now.tree != nil {
		if f := list.Still(was, now.tree); f != nil && f.Focused {
			a.before = now
			return f, nil
		}
	}
	return nil, sayf("%s was tapped and did not take the focus, so nothing was typed. Call elements to see what is there now.", a.named)
}

func (d *Desk) scroll(ctx context.Context, g given) mcp.Answer {
	return d.act(ctx, g, needsElements, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		way := toward(g.text("direction"))
		box := screen.Box{X1: 0, Y1: 0, X2: a.before.scale.Width, Y2: a.before.scale.Height}
		where := ""
		var meant *screen.Node
		if id := g.text("id"); id != "" {
			if err := d.aimAt(a, id); err != nil {
				return "", doing{}, err
			}
			meant, box, where = a.node, a.node.Box.Within(box), " in "+a.named
		} else if n := mainScroller(a.before.tree, way, box); n != nil {
			meant, box = n, n.Box.Within(box)
		}
		if box.Empty() {
			return "", doing{}, sayf("The size of %s's screen could not be read, so it was not scrolled. Try again.", p.Name())
		}
		var o doing
		a.x, a.y, o = scrollIn(box, way)
		a.point = true
		a.step = &sessionlog.Step{Kind: "scroll", Direction: way.finger()}
		if a.before.tree != nil {
			at := a.before.tree.ScrollerAt(a.x, a.y)
			if meant != nil && meant.Scrolls() {
				at = a.before.tree.ScrollerOf(meant)
			}
			a.step.ScrollContainer, a.step.Unique, a.step.Addressable = d.address(at)
			a.node = at.Node
		}
		a.step.Instruction = d.scrolled(way, a.node, a.said)
		return "Scrolled " + string(way) + where, o, nil
	})
}

// mainScroller is the largest element on the screen that scrolls that way.
func mainScroller(t *screen.Tree, way toward, whole screen.Box) *screen.Node {
	if t == nil {
		return nil
	}
	var best *screen.Node
	for _, n := range t.Nodes {
		if n.Scrollable && strings.Contains(n.Class, "Horizontal") == way.sideways() && !n.Box.Within(whole).Empty() {
			if best == nil || n.Box.Within(whole).Area() > best.Box.Within(whole).Area() {
				best = n
			}
		}
	}
	return best
}

// keys is each key a person would press on the phone itself, and Android's number for it.
var keys = []struct {
	name string
	code int
}{{"back", 4}, {"home", 3}, {"recents", 187}, {"enter", 66}, {"wake", 224}}

func keyNames() []string {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.name
	}
	return names
}

func (d *Desk) press(ctx context.Context, g given) mcp.Answer {
	key := g.text("key")
	if key == "wake" {
		return d.wake(ctx, g)
	}
	return d.act(ctx, g, needsFacts, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		for _, k := range keys {
			if k.name == key {
				a.step = &sessionlog.Step{Kind: key, Instruction: "Press " + key}
				if key == "back" {
					a.step.Instruction = "Go back"
				}
				return "Pressed " + key, doing{line: fmt.Sprintf("input keyevent %d", k.code)}, nil
			}
		}
		return "", doing{}, sayf("There is no key %q.", key)
	})
}

// wake turns the screen on, and lets a lock screen that needs no code go. It never tries a code.
func (d *Desk) wake(ctx context.Context, g given) mcp.Answer {
	return d.on(ctx, g, needsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		l, _, err := d.look(ctx, p, doing{line: "input keyevent 224; wm dismiss-keyguard"}, nil)
		if err != nil {
			return mcp.Answer{}, err
		}
		a.after = l
		switch {
		case l.locked:
			return mcp.Answer{}, locked(p.Name())
		case l.off:
			return mcp.Answer{}, sayf("%s's screen did not turn on. Ask the person to wake it.", p.Name())
		}
		words := p.Name() + "'s screen is on. In front: " + l.app + "."
		if front := d.front(l); front != "" {
			words = p.Name() + "'s screen is on. " + front
		}
		if g.yes("show_elements") && l.tree != nil {
			words += "\n" + d.list(p, l, "")
		}
		return answer(words), nil
	})
}

// ── APPS ─────────────────────────────────────────────────────────────────────────────────────────────────────────────

// appsLine lists what has an icon, then what the person installed.
const appsLine = "cmd package query-activities --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER; echo nth-installed; pm list packages -3"

// appsOn is every app with an icon and the screen its icon opens, and which of them the person installed. installed holds those
// without an icon too.
func (d *Desk) appsOn(ctx context.Context, p *phone) (opens map[string]string, installed map[string]bool, err error) {
	out, err := d.shell(ctx, p, "", appsLine)
	if err != nil {
		return nil, nil, d.adbTrouble(ctx, p, err)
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

func (d *Desk) apps(ctx context.Context, g given) mcp.Answer {
	return d.on(ctx, g, needsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		opens, installed, err := d.appsOn(ctx, p)
		if err != nil {
			return mcp.Answer{}, err
		}
		find := strings.ToLower(g.text("find"))
		var names []string
		own := 0
		for app := range opens {
			switch {
			case find != "" && !strings.Contains(strings.ToLower(app), find):
			case find == "" && !installed[app]:
				own++
			default:
				names = append(names, app)
			}
		}
		sort.Strings(names)
		words := fmt.Sprintf("On %s:\n%s", p.Name(), strings.Join(names, "\n"))
		switch {
		case len(names) == 0 && find != "":
			return answer(fmt.Sprintf("No app on %s has %q in its package name.", p.Name(), d.mask(clipped(g.text("find"), 60)))), nil
		case len(names) == 0:
			words = fmt.Sprintf("The person has installed no app on %s.", p.Name())
		}
		if own > 0 {
			words += fmt.Sprintf("\n%d more came with the phone; find one by a part of its name, such as settings.", own)
		}
		return answer(words), nil
	})
}

// known is the app a call names, held to a package name's shape.
func known(app string) error {
	if !appShape.MatchString(app) {
		return sayf("%q is not a package name, which looks like com.example.shop. Call apps to see them.", clipped(app, 60))
	}
	return nil
}

// icon is the screen the icon of an app opens, "" for an app without one. What each app opens is asked of a phone once.
func (d *Desk) icon(ctx context.Context, p *phone, app string) (string, error) {
	if p.opens[app] == "" {
		opens, _, err := d.appsOn(ctx, p)
		if err != nil {
			return "", err
		}
		p.opens = opens
	}
	return p.opens[app], nil
}

func (d *Desk) openApp(ctx context.Context, g given) mcp.Answer {
	app := g.text("app")
	return d.act(ctx, g, needsFacts, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		if err := known(app); err != nil {
			return "", doing{}, err
		}
		icon, err := d.icon(ctx, p, app)
		if err != nil {
			return "", doing{}, err
		}
		if icon == "" {
			return "", doing{}, sayf("%s has no app %s that can be opened. Call apps to see the ones it has.", p.Name(), app)
		}
		a.app = app
		a.step = &sessionlog.Step{Kind: "open_app", Value: app, Instruction: "Open " + app}
		// ONLY WHAT THE APP'S OWN ICON DOES: its launcher screen, found on the phone, and no link, no other screen and no extra, which is
		// what internal/allowed refuses a lease.
		return "Opened " + app, doing{line: "am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n '" + icon + "'"}, nil
	})
}

func (d *Desk) stopApp(ctx context.Context, g given) mcp.Answer {
	app := g.text("app")
	return d.act(ctx, g, needsFacts, func(ctx context.Context, p *phone, a *deed) (string, doing, error) {
		if err := known(app); err != nil {
			return "", doing{}, err
		}
		icon, err := d.icon(ctx, p, app)
		if err != nil {
			return "", doing{}, err
		}
		if icon == "" {
			return "", doing{}, sayf("%s has no app %s with an icon, and nothing else is stopped. Call apps to see the ones it has.", p.Name(), app)
		}
		a.step = &sessionlog.Step{Kind: "stop_app", Value: app, Instruction: "Stop " + app}
		return "Stopped " + app, doing{line: "am force-stop " + app}, nil
	})
}

// ── AN APP'S LOG ─────────────────────────────────────────────────────────────────────────────────────────────────────

const (
	logLines     = 40
	logLinesMost = 200
	logLineLong  = 240
)

func (d *Desk) logs(ctx context.Context, g given) mcp.Answer {
	app := g.text("app")
	most := logLines
	if n := g.number("lines"); n != nil {
		most = min(max(int(*n), 1), logLinesMost)
	}
	return d.on(ctx, g, needsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		if err := known(app); err != nil {
			return mcp.Answer{}, err
		}
		level := "V"
		if g.yes("errors") {
			level = "W"
		}
		line := fmt.Sprintf("p=$(pidof %s); if [ -n \"$p\" ]; then echo nth-running; logcat -d -v time -t %d --pid=${p%%%% *} '*:%s'; else echo nth-gone; logcat -b crash -d -v time -t 400; fi", app, logLinesMost*5, level)
		out, err := d.Ask(ctx, android.Question{Args: []string{"-s", p.ID, "shell", line}, Max: 4 << 20})
		if err != nil {
			return mcp.Answer{}, d.adbTrouble(ctx, p, err)
		}
		running := strings.Contains(string(out), "nth-running")
		lines := logLinesOf(string(out), app, running)
		words := fmt.Sprintf("%s on %s, newest last:", app, p.Name())
		if !running {
			words = fmt.Sprintf("%s is not running on %s. Its last crash:", app, p.Name())
		}
		if len(lines) == 0 {
			words = fmt.Sprintf("%s is running on %s and has logged nothing lately.", app, p.Name())
			if !running {
				words = fmt.Sprintf("%s is not running on %s, and no crash of it is kept. Open it first.", app, p.Name())
			}
			return answer(words), nil
		}
		if len(lines) > most {
			lines = lines[len(lines)-most:]
		}
		for i := range lines {
			lines[i] = clipped(d.mask(lines[i]), logLineLong)
		}
		return answer(words + "\n" + strings.Join(lines, "\n")), nil
	})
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

// ── CHANGING APPS, only with --allow-app-changes ─────────────────────────────────────────────────────────────────────

func (d *Desk) install(ctx context.Context, g given) mcp.Answer {
	path := g.text("path")
	return d.on(ctx, g, needsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		if !filepath.IsAbs(path) {
			return mcp.Answer{}, sayf("Give the whole path of the .apk file, from the root of the disk.")
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".apk") {
			return mcp.Answer{}, sayf("There is no .apk file at %s on this computer.", clipped(path, 200))
		}
		ctx, stop := context.WithTimeout(ctx, 5*time.Minute)
		defer stop()
		out, err := d.Ask(ctx, android.Question{Args: []string{"-s", p.ID, "install", "-r", path}})
		return d.came(ctx, p, string(out), err, "Installed "+filepath.Base(path))
	})
}

func (d *Desk) uninstall(ctx context.Context, g given) mcp.Answer {
	return d.change(ctx, g, "pm uninstall ", "Uninstalled ")
}

func (d *Desk) clearData(ctx context.Context, g given) mcp.Answer {
	return d.change(ctx, g, "pm clear ", "Deleted all data of ")
}

// change does one thing to an app the person installed, and to no other.
func (d *Desk) change(ctx context.Context, g given, line, did string) mcp.Answer {
	app := g.text("app")
	return d.on(ctx, g, needsNothing, func(ctx context.Context, p *phone, a *deed) (mcp.Answer, error) {
		if err := known(app); err != nil {
			return mcp.Answer{}, err
		}
		_, installed, err := d.appsOn(ctx, p)
		if err != nil {
			return mcp.Answer{}, err
		}
		if !installed[app] {
			return mcp.Answer{}, sayf("%s is not an app the person installed on %s, so nothing was changed. Call apps to see the ones that are.", app, p.Name())
		}
		out, err := d.shell(ctx, p, "", line+app)
		return d.came(ctx, p, out, err, did+app)
	})
}

// came reads what Android's package manager said: Success, or Failure with its own word for why.
func (d *Desk) came(ctx context.Context, p *phone, out string, err error, did string) (mcp.Answer, error) {
	p.opens = nil // another app opens now, or one less
	if err == nil && strings.Contains(out, "Success") {
		return answer(did + " on " + p.Name() + "."), nil
	}
	if err == nil {
		last := strings.Fields(out)
		if len(last) == 0 {
			last = []string{"it", "gave", "no", "reason"}
		}
		err = errors.New(strings.Join(last, " "))
	}
	return mcp.Answer{}, d.adbTrouble(ctx, p, err)
}
