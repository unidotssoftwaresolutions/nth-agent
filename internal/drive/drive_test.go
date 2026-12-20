package drive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// ── the desk these tests sit at: a real Probe and real tools, over a stand-in phone ──────────────────────────────────

type kept struct{ entries []sessionlog.Entry }

func (k *kept) Add(e sessionlog.Entry) error { k.entries = append(k.entries, e); return nil }

// inThePhonesTime runs a test on a clock of its own, which moves only while everything in it waits. WHAT THE COMPUTER COMPUTES TAKES NO TIME
// there, and a wait costs the computer nothing: every time limit, beat and pace below is the real one, and a slow computer, the race detector
// or a busy one beside it decides nothing. The tests take as long as their sums do, so they run side by side.
func inThePhonesTime(t *testing.T, test func(t *testing.T)) {
	t.Parallel()
	synctest.Test(t, test)
}

func desk(t *testing.T, p *fakephone.Phone) (*Desk, *kept) {
	t.Helper()
	if time.Now().Year() != 2000 { // where synctest's clock begins
		t.Fatal("a test of the stand-in phone runs inThePhonesTime, or the speed of this computer decides it")
	}
	log := &kept{}
	run := func(ctx context.Context, args ...string) (string, error) {
		out, err := p.Answer(ctx, args, "")
		return string(out), err
	}
	probe := android.Probe{Run: run, Enabled: true}
	d := &Desk{
		Driver: &Android{
			Ask:          func(ctx context.Context, q android.Question) ([]byte, error) { return p.Answer(ctx, q.Args, q.Input) },
			Probe:        probe.Outcome,
			StillOffered: probe.StillOffered,
			Now:          time.Now,
		},
		Hold: func(string) (func(), error) { return func() {}, nil },
		Log:  log,
		Now:  time.Now,
	}
	t.Cleanup(d.LetGo)
	return d, log
}

// theAndroid is d's driver, for a test that changes what its phone answers.
func theAndroid(d *Desk) *Android { return d.Driver.(*Android) }

// droidOf is what the driver knows of the stand-in phone.
func droidOf(d *Desk) *droid { return d.phones[fakephone.Serial].dev.(*droid) }

func call(t *testing.T, d *Desk, name string, args map[string]any) mcp.Answer {
	t.Helper()
	for _, tool := range d.Tools() {
		if tool.Name == name {
			return tool.Call(context.Background(), args)
		}
	}
	t.Fatalf("there is no tool %s", name)
	return mcp.Answer{}
}

func words(a mcp.Answer) string {
	var s []string
	for _, c := range a.Content {
		if c.Type == "text" {
			s = append(s, c.Text)
		}
	}
	return strings.Join(s, "\n")
}

func works(t *testing.T, d *Desk, name string, args map[string]any, says ...string) string {
	t.Helper()
	a := call(t, d, name, args)
	return holds(t, name, a, false, says)
}

func refuses(t *testing.T, d *Desk, name string, args map[string]any, says ...string) string {
	t.Helper()
	a := call(t, d, name, args)
	return holds(t, name, a, true, says)
}

func holds(t *testing.T, name string, a mcp.Answer, failed bool, says []string) string {
	t.Helper()
	if a.Failed != failed {
		t.Fatalf("%s: failed = %v, want %v: %s", name, a.Failed, failed, words(a))
	}
	for _, s := range says {
		if !strings.Contains(words(a), s) {
			t.Fatalf("%s does not say %q:\n%s", name, s, words(a))
		}
	}
	return words(a)
}

// idOf is the id on the line of the latest list that holds what.
func idOf(t *testing.T, list, what string) string {
	t.Helper()
	for _, line := range strings.Split(list, "\n") {
		if id, _, _ := strings.Cut(line, " "); strings.Contains(line, what) && !strings.HasPrefix(line, `"`) {
			return id
		}
	}
	t.Fatalf("no element %q in:\n%s", what, list)
	return ""
}

// ran is every command line the phone was given. Pictures may still be under way after a call has its answer, so the phone is asked for them.
func ran(p *fakephone.Phone) (lines []string) {
	p.Be(func() { lines = slices.Clone(p.Ran) })
	return lines
}

func touched(p *fakephone.Phone) []string {
	var lines []string
	for _, line := range ran(p) {
		if strings.Contains(line, "nth-did") || strings.Contains(line, "shell input ") || strings.Contains(line, "input text") || strings.Contains(line, "shell am ") || strings.Contains(line, "shell pm ") {
			lines = append(lines, line)
		}
	}
	return lines
}

func names(tools []mcp.Tool) []string {
	var n []string
	for _, t := range tools {
		n = append(n, t.Name)
	}
	return n
}

// ── what is in the list ──────────────────────────────────────────────────────────────────────────────────────────────

func TestReadOnlyListsOnlyWhatLooks(t *testing.T) { inThePhonesTime(t, readOnlyListsOnlyWhatLooks) }

func readOnlyListsOnlyWhatLooks(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	d.ReadOnly = true
	if got := names(d.Tools()); !slices.Equal(got, []string{"devices", "elements", "screen", "apps", "logs"}) {
		t.Fatalf("--read-only lists %v", got)
	}
}

func TestChangingAppsIsListedOnlyWhenAllowed(t *testing.T) {
	inThePhonesTime(t, changingAppsIsListedOnlyWhenAllowed)
}

func changingAppsIsListedOnlyWhenAllowed(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	for _, name := range []string{"install", "uninstall", "clear_data"} {
		if slices.Contains(names(d.Tools()), name) {
			t.Fatalf("%s is in the list without --allow-app-changes", name)
		}
	}
	d.AppChanges = true
	for _, tool := range d.Tools() {
		if slices.Contains([]string{"install", "uninstall", "clear_data"}, tool.Name) != tool.Destroys {
			t.Fatalf("%s: marked as destructive = %v", tool.Name, tool.Destroys)
		}
	}
	if len(d.Tools()) != len(tools()) {
		t.Fatal("--allow-app-changes must list every tool")
	}
}

func TestTheInstructionsFitTheFirst512Characters(t *testing.T) {
	if n := len([]rune(Instructions)); n > 512 {
		t.Fatalf("%d characters: Codex reads 512", n)
	}
}

// ── a whole use ──────────────────────────────────────────────────────────────────────────────────────────────────────

func TestAnAIToolSignsInAndReadsWhatCame(t *testing.T) {
	inThePhonesTime(t, anAIToolSignsInAndReadsWhatCame)
}

func anAIToolSignsInAndReadsWhatCame(t *testing.T) {
	p := fakephone.New()
	d, log := desk(t, p)
	works(t, d, "devices", nil, fakephone.Serial+": Pixel 8", "Android 16", "1080x2400", "ready")

	list := works(t, d, "elements", nil, "com.example.shop, 461x1024", `"Welcome back"`, "password field", "empty")
	works(t, d, "type", map[string]any{"id": idOf(t, list, "Email"), "text": "ada lovelace%son @home"}, `Typed "ada lovelace%son @home" into "Email" field`)
	if p.Fields["email"] != "ada lovelace%son @home" {
		// The stand-in writes a space for %s as Android does, so this text arrives whole only when it was split.
		t.Fatalf("the field holds %q", p.Fields["email"])
	}
	list = works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in"), "show_elements": true}, `Tapped "Sign in" button on Pixel 8. The screen changed. New: "Enter your password".`)

	list = works(t, d, "elements", nil)
	works(t, d, "type", map[string]any{"id": idOf(t, list, "password field"), "text": "correct horse", "secret": true, "step": "sign in"}, "Typed a secret into")
	list = works(t, d, "elements", nil, "password field", "filled")
	after := works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in"), "show_elements": true}, "The screen changed.", `"Lobby"`)
	works(t, d, "tap", map[string]any{"id": idOf(t, after, `"Reset"`)}, `Tapped "Reset" button on Pixel 8. The screen changed.`)
	works(t, d, "elements", nil, "Touched: Reset")
	works(t, d, "tap", map[string]any{"x": 418.0, "y": 182.0}, `Tapped 418,182 ("Reset" button)`)
	works(t, d, "scroll", map[string]any{"direction": "down"}, "Scrolled down on Pixel 8. The screen changed.")
	works(t, d, "elements", nil, "Oak Tray")
	works(t, d, "press", map[string]any{"key": "home"}, "Pressed home", "In front now: com.google.android.apps.nexuslauncher")
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop}, "Opened "+fakephone.Shop)
	works(t, d, "stop_app", map[string]any{"app": fakephone.Shop}, "Stopped "+fakephone.Shop)

	if d.phones[fakephone.Serial] == nil || len(log.entries) == 0 {
		t.Fatal("the phone is claimed and the session is kept")
	}
}

// ── an old id ────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestAnOldIdIsRefusedAndNothingIsTouched(t *testing.T) {
	inThePhonesTime(t, anOldIdIsRefusedAndNothingIsTouched)
}

func anOldIdIsRefusedAndNothingIsTouched(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	first := idOf(t, works(t, d, "elements", nil), "Sign in")
	second := idOf(t, works(t, d, "elements", nil), "Sign in")
	refuses(t, d, "tap", map[string]any{"id": first}, "not on the latest list", "Call elements again.")
	refuses(t, d, "tap", map[string]any{"id": "z99"}, "Call elements again.")

	p.Be(func() { p.Screen = "home" }) // the app was left behind the AI tool's back
	refuses(t, d, "tap", map[string]any{"id": second}, "has changed since", "nothing was touched. Call elements again.")
	refuses(t, d, "type", map[string]any{"id": second, "text": "x"}, "Call elements again.")
	if got := touched(p); len(got) != 0 {
		t.Fatalf("something was touched: %v", got)
	}
}

func TestTwoElementsAlikeAreToldApartOnlyWhileNothingMoved(t *testing.T) {
	inThePhonesTime(t, twoElementsAlikeAreToldApartOnlyWhileNothingMoved)
}

func twoElementsAlikeAreToldApartOnlyWhileNothingMoved(t *testing.T) {
	p := fakephone.New()
	p.Screen = "twins"
	d, _ := desk(t, p)
	list := strings.Split(works(t, d, "elements", nil), "\n")
	second, _, _ := strings.Cut(list[2], " ")
	works(t, d, "tap", map[string]any{"id": second}, `Tapped "Buy" button`)
	if p.Fields["bought"] != "750" {
		t.Fatalf("the second one was meant, and the tap was at y %s", p.Fields["bought"])
	}
	p.Be(func() { p.Fields["banner"], p.Fields["bought"] = "Sale", "" })
	refuses(t, d, "tap", map[string]any{"id": second}, "Call elements again.")
	if p.Fields["bought"] != "" {
		t.Fatal("one of two alike was touched after the screen moved")
	}
}

// ── a secret ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestASecretNeverComesBack(t *testing.T) { inThePhonesTime(t, aSecretNeverComesBack) }

func aSecretNeverComesBack(t *testing.T) {
	const secret = "correct horse 9!"
	p := fakephone.New()
	p.ShowsField = true // the person asked Android to show the letters
	d, log := desk(t, p)
	var said []string
	say := func(name string, args map[string]any) {
		t.Helper()
		said = append(said, works(t, d, name, args))
	}
	list := works(t, d, "elements", nil)
	// secret is left out: a password field is enough.
	say("type", map[string]any{"id": idOf(t, list, "password field"), "text": secret})
	if p.Fields["password"] != secret {
		t.Fatalf("the phone got %q", p.Fields["password"])
	}
	say("elements", nil)
	say("logs", map[string]any{"app": fakephone.Shop})
	refuses(t, d, "open_app", map[string]any{"app": secret})
	for _, s := range said {
		if strings.Contains(s, secret) {
			t.Fatalf("the secret came back:\n%s", s)
		}
	}
	if !strings.Contains(said[2], "signed in with ••••") {
		t.Fatalf("the app's own log holds the secret, and it is masked there:\n%s", said[2])
	}
	for _, e := range log.entries {
		if strings.Contains(string(asJSON(t, e)), secret) {
			t.Fatalf("the session log holds the secret: %s", asJSON(t, e))
		}
	}
	for _, line := range ran(p) {
		if strings.Contains(line, "correct") {
			t.Fatalf("the secret was an argument of a command, where another account can read it: %s", line)
		}
	}
}

func TestAPasswordFieldIsPaintedOverInThePicture(t *testing.T) {
	inThePhonesTime(t, aPasswordFieldIsPaintedOverInThePicture)
}

func aPasswordFieldIsPaintedOverInThePicture(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	a := call(t, d, "screen", nil)
	if a.Failed || len(a.Content) != 2 || a.Content[1].MimeType != "image/jpeg" {
		t.Fatalf("screen answered %s", words(a))
	}
	img, err := jpeg.Decode(bytes.NewReader(a.Content[1].Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 461 || b.Dy() != 1024 {
		t.Fatalf("the picture is %v, and elements speaks of 461x1024", b)
	}
	blue := false
	for y := range 1024 {
		for x := range 461 {
			r, g, b, _ := img.At(x, y).RGBA()
			if r>>8 > 150 && g>>8 < 90 && b>>8 < 90 {
				t.Fatalf("the password field shows at %d,%d", x, y)
			}
			blue = blue || (b>>8 > 150 && r>>8 < 90)
		}
	}
	if !blue {
		t.Fatal("the rest of the screen must still be there")
	}
}

func TestNoPictureIsSentWhenAFieldCouldNotBePaintedOver(t *testing.T) {
	inThePhonesTime(t, noPictureIsSentWhenAFieldCouldNotBePaintedOver)
}

func noPictureIsSentWhenAFieldCouldNotBePaintedOver(t *testing.T) {
	p := fakephone.New()
	p.Screen, p.Keyboard = "moving", true
	d, _ := desk(t, p)
	refuses(t, d, "screen", nil, "No picture", "Try again in a moment.")
	p.Be(func() { p.Keyboard = false })
	works(t, d, "screen", nil, "Its elements cannot be read: its screen never stops moving.")
	refuses(t, d, "elements", nil, "never stops moving", "Call screen to see it, and tap by x and y.")
}

// ── which phone ──────────────────────────────────────────────────────────────────────────────────────────────────────

func TestOnlyAPhoneOfferedHereIsEverUsed(t *testing.T) {
	inThePhonesTime(t, onlyAPhoneOfferedHereIsEverUsed)
}

func onlyAPhoneOfferedHereIsEverUsed(t *testing.T) {
	p := fakephone.New()
	p.OverWiFi = true
	d, _ := desk(t, p)
	for _, id := range []string{"192.168.1.20:5555", "R5CT99ZZZZZ", "-s", "x; reboot"} {
		refuses(t, d, "press", map[string]any{"device": id, "key": "back"}, "is not a phone offered here, so nothing was done")
	}
	for _, line := range ran(p) {
		if strings.Contains(line, "-s 192") || strings.Contains(line, "R5CT99") {
			t.Fatalf("a phone outside the offered ones was asked: %s", line)
		}
	}
	works(t, d, "devices", nil, "192.168.1.20:5555: not offered")

	p.Be(func() { p.Second = true })
	refuses(t, d, "elements", nil, "More than one phone", fakephone.Serial, "R5CT20FGHIJ")
	d.Only = []string{"R5CT20FGHIJ"}
	works(t, d, "elements", nil)
	refuses(t, d, "elements", map[string]any{"device": fakephone.Serial}, "is not a phone offered here")
}

func TestAPhoneThatCannotBeTouchedIsSaid(t *testing.T) {
	inThePhonesTime(t, aPhoneThatCannotBeTouchedIsSaid)
}

func aPhoneThatCannotBeTouchedIsSaid(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	id := idOf(t, list, "Sign in")
	p.Be(func() { p.Off = true })
	refuses(t, d, "tap", map[string]any{"id": id}, "screen is off", `"wake"`)
	works(t, d, "press", map[string]any{"key": "wake"}, "screen is on")
	p.Be(func() { p.Locked = true })
	refuses(t, d, "tap", map[string]any{"id": id}, "locked behind its code", "Ask the person to unlock it")
	refuses(t, d, "screen", nil, "locked behind its code")
	d.LetGo()
	refuses(t, d, "elements", nil, "locked behind its code")
	works(t, d, "devices", nil, "cannot be used", "Ask the person to unlock it.")
	p.Be(func() { p.Locked, p.Gone = false, true })
	refuses(t, d, "elements", nil, android.NoPhone)
	works(t, d, "devices", nil, android.NoPhone)
	if got := touched(p); len(got) != 1 { // the wake alone
		t.Fatalf("a phone that cannot be touched was touched: %v", got)
	}
}

func TestAPhoneInUseElsewhereIsLeftAlone(t *testing.T) {
	inThePhonesTime(t, aPhoneInUseElsewhereIsLeftAlone)
}

func aPhoneInUseElsewhereIsLeftAlone(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	d.Hold = func(string) (func(), error) { return nil, state.ErrPhoneHeld }
	refuses(t, d, "elements", nil, "is in use", "connect")
	d.Hold = func(string) (func(), error) { return nil, errors.New("no room") }
	refuses(t, d, "elements", nil, "cannot be used: no room.")
}

func TestAPhoneNobodyUsesIsGivenBack(t *testing.T) { inThePhonesTime(t, aPhoneNobodyUsesIsGivenBack) }

func aPhoneNobodyUsesIsGivenBack(t *testing.T) {
	d, _ := desk(t, fakephone.New())
	back := make(chan struct{})
	d.Hold = func(string) (func(), error) { return func() { close(back) }, nil }
	works(t, d, "elements", nil)
	began := time.Now()
	<-back
	if after := time.Since(began); after != letGoAfter {
		t.Fatalf("it was given back %v after it was last used", after)
	}
}

// ── what stands in front of the app ──────────────────────────────────────────────────────────────────────────────────

func TestAPermissionAndACrashAreSaidPlainly(t *testing.T) {
	inThePhonesTime(t, aPermissionAndACrashAreSaidPlainly)
}

func aPermissionAndACrashAreSaidPlainly(t *testing.T) {
	p := fakephone.New()
	p.Screen = "lobby"
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, `"Live"`)}, `Android is asking for a permission: "Allow Shop to take pictures and record video?".`)
	list = works(t, d, "elements", nil, "asking for a permission")
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "While using")})
	list = works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, `"Offers"`)}, "com.example.shop crashed: java.lang.IllegalStateException: the offers list is empty.")
	works(t, d, "elements", nil, `An app has crashed, and Android is saying so: "Shop keeps stopping".`)
	works(t, d, "logs", map[string]any{"app": fakephone.Shop}, "is not running", "Its last crash", "Offers.kt:42")
	// An app that dies as it opens leaves no dialog.
	p.Be(func() { p.Screen, p.Crashed = "home", 0 })
	works(t, d, "open_app", map[string]any{"app": "com.example.notes"}, "com.example.notes crashed:")
}

// ── mistakes ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestAMistakeSaysWhatToDoNext(t *testing.T) { inThePhonesTime(t, aMistakeSaysWhatToDoNext) }

func aMistakeSaysWhatToDoNext(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	for _, c := range []struct {
		tool string
		args map[string]any
		says string
	}{
		{"tap", nil, "an id from elements, or x and y"},
		{"tap", map[string]any{"x": 5.0}, "x and y"},
		{"tap", map[string]any{"x": 461.0, "y": 3.0}, "is outside Pixel 8's screen, whose picture is 461x1024"},
		{"tap", map[string]any{"id": "a1", "x": 5.0, "y": 5.0}, "not both"},
		{"tap", map[string]any{"where": "there"}, `tap has no argument "where". It takes: id, x, y`},
		{"press", map[string]any{"key": "volume"}, "must be one of back, home"},
		{"press", nil, "press needs key."},
		{"type", map[string]any{"text": "naïve"}, `'ï' cannot be typed`},
		{"type", map[string]any{"text": "one\ntwo"}, "line break"},
		{"type", map[string]any{"text": "x"}, "No field on Pixel 8 has the focus"},
		{"open_app", map[string]any{"app": "com.example.absent"}, "Call apps"},
		{"open_app", map[string]any{"app": "x; reboot"}, "is not a package name"},
		{"stop_app", map[string]any{"app": "com.android.systemui"}, "Call apps"},
	} {
		refuses(t, d, c.tool, c.args, c.says)
	}
	if got := touched(p); len(got) != 0 {
		t.Fatalf("a mistake touched the phone: %v", got)
	}
}

func TestAppsAndTheirChanges(t *testing.T) { inThePhonesTime(t, appsAndTheirChanges) }

func appsAndTheirChanges(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	d.AppChanges = true
	works(t, d, "apps", nil, "com.example.shop", "1 more came with the phone")
	works(t, d, "apps", map[string]any{"find": "settings"}, "com.android.settings")
	refuses(t, d, "uninstall", map[string]any{"app": "com.android.settings"}, "is not an app the person installed")
	refuses(t, d, "install", map[string]any{"path": "app.apk"}, "whole path")
	refuses(t, d, "install", map[string]any{"path": filepath.Join(t.TempDir(), "app.apk")}, "There is no .apk file")
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	works(t, d, "install", map[string]any{"path": apk}, "Installed app.apk on Pixel 8.")
	works(t, d, "clear_data", map[string]any{"app": fakephone.Shop}, "Deleted all data of com.example.shop")
	works(t, d, "uninstall", map[string]any{"app": fakephone.Shop}, "Uninstalled com.example.shop")
}

// ── the record ───────────────────────────────────────────────────────────────────────────────────────────────────────

func TestAnActionIsKeptAsTheRecorderWouldKeepIt(t *testing.T) {
	inThePhonesTime(t, anActionIsKeptAsTheRecorderWouldKeepIt)
}

func anActionIsKeptAsTheRecorderWouldKeepIt(t *testing.T) {
	p := fakephone.New()
	p.Screen = "lobby"
	d, log := desk(t, p)
	list := works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, `"Reset"`), "step": "clear the count"})
	works(t, d, "scroll", map[string]any{"direction": "down"})
	tap := log.entries[1]
	if s := tap.Step; s == nil || s.Kind != "tap" || s.Selector != "accessibility-id=Reset" || !s.Unique || s.Instruction != "Tap the Reset button" || s.Said != "clear the count" {
		t.Fatalf("the tap is kept as %s", asJSON(t, tap))
	}
	if tap.Element == nil || tap.Element.Class != "android.widget.Button" || tap.Element.ContentDesc != "Reset" || tap.ScreenChanged == nil || !*tap.ScreenChanged {
		t.Fatalf("the tap is kept as %s", asJSON(t, tap))
	}
	// The Recorder names a scroll by the way the finger moves; the sentence says the way the person looked.
	if s := log.entries[2].Step; s.Kind != "scroll" || s.Direction != "up" || s.Instruction != "Scroll down the list" || s.ScrollContainer != "resource-id=lobby_page" {
		t.Fatalf("the scroll is kept as %s", asJSON(t, log.entries[2]))
	}
}

// THE SEARCH SCREEN OF THE FIRST LIVE TEST, as close as a screen written by hand comes: typing was kept as a tap on the suggestion over the field.
func TestWhatWasTypedIsKeptAtTheFieldsOwnAddress(t *testing.T) {
	inThePhonesTime(t, whatWasTypedIsKeptAtTheFieldsOwnAddress)
}

func whatWasTypedIsKeptAtTheFieldsOwnAddress(t *testing.T) {
	p := fakephone.New()
	p.Screen, p.Focus, p.Keyboard = "search", "search", true
	d, log := desk(t, p)
	list := works(t, d, "elements", nil, `field "Search settings" empty focused`, `"lamp"`)
	works(t, d, "type", map[string]any{"id": idOf(t, list, "field"), "text": "oak"}, `Typed "oak" into "Search settings" field`)
	works(t, d, "type", map[string]any{"text": " tray"})
	for i, want := range []string{"Type oak into the Search settings field", "Type tray into the Search settings field"} {
		s := log.entries[1+i].Step
		if s.Selector != "resource-id=com.example.shop:id/search_text" || !s.Unique || s.Instruction != want {
			t.Fatalf("kept as %s", asJSON(t, s))
		}
	}
	if e := log.entries[2]; e.Element.Text != "" || e.Element.TextKept == nil || e.Step.Value != " tray" {
		t.Fatalf("kept as %s", asJSON(t, e))
	}
	works(t, d, "tap", map[string]any{"id": idOf(t, works(t, d, "elements", nil), `"Search"`)})
	if s := log.entries[4].Step; s.Instruction != "Tap the Search button" || s.Selector != "accessibility-id=Search" {
		t.Fatalf("kept as %s", asJSON(t, s))
	}
}

// Every step's words name what it was on as a person would.
func TestAStepsWords(t *testing.T) {
	d, button := &Desk{}, "android.widget.Button"
	for _, c := range []struct {
		does, noun, said, want string
		on                     *screen.Node
	}{
		{"Tap", "", "open it", "Tap Search", &screen.Node{Desc: "Search"}},
		{"Tap", "", "", "Tap the Search button", &screen.Node{Desc: "Search", Class: button}},
		{"Tap", "", "", "Tap the Back button", &screen.Node{Desc: "Back button", Class: button}},
		{"Tap", "", "open the search", "open the search", &screen.Node{ResourceID: "x:id/search_plate"}},
		{"Tap", "", "", "Tap the search plate", &screen.Node{ResourceID: "x:id/search_plate"}},
		{"Long-press", "", "", "Long-press the button", &screen.Node{Class: button}},
		{"Tap", "", "", "Tap the screen at 5,7", &screen.Node{Class: "android.view.View"}},
		{"Tap", "", "", "Tap the screen at 5,7", nil},
		{"Type a secret into", "field", "", "Type a secret into the focused field", nil},
	} {
		got, taken := d.named(&deed{meant: c.on, said: c.said, x: 5, y: 7}, c.does, c.noun)
		if got != c.want || taken != (got == c.said) {
			t.Errorf("%q taken=%v, want %q", got, taken, c.want)
		}
	}
	// AN AI TOOL THAT SAYS THE AGENT'S OWN SENTENCE has not had its words taken: the log says which it is, not the words.
	if got, taken := d.named(&deed{meant: &screen.Node{Desc: "Search", Class: button}, said: "Tap the Search button"}, "Tap", ""); got != "Tap the Search button" || taken {
		t.Errorf("%q taken=%v", got, taken)
	}
	for way, want := range map[toward]string{"down": "Scroll down the Settings list", "up": "Scroll up the Settings list", "right": "Scroll right in the Settings list"} {
		if got, taken := d.scrolled(way, &screen.Node{Desc: "Settings"}, "look for it"); got != want || taken {
			t.Errorf("%q taken=%v, want %q", got, taken, want)
		}
	}
	if got, taken := d.scrolled("down", &screen.Node{}, "look for it"); got != "look for it" || !taken {
		t.Error(got, taken)
	}
	if got, taken := d.scrolled("down", &screen.Node{}, ""); got != "Scroll down the list" || taken {
		t.Error(got, taken)
	}
	// The finger goes the other way, every way.
	for way, finger := range map[toward]sessionlog.Finger{"down": "up", "up": "down", "left": "right", "right": "left"} {
		swipe := scrollIn(screen.Box{X2: 100, Y2: 100}, way)
		o, err := (&droid{}).doingOf(swipe)
		if err != nil {
			t.Fatal(err)
		}
		var ax, ay, bx, by, ms int
		if _, err := fmt.Sscanf(o.line, "input swipe %d %d %d %d %d", &ax, &ay, &bx, &by, &ms); err != nil || ax != swipe.X || ay != swipe.Y {
			t.Fatal(o.line)
		}
		went := map[bool]sessionlog.Finger{true: "up", false: "down"}[by < ay]
		if ay == by {
			went = map[bool]sessionlog.Finger{true: "left", false: "right"}[bx < ax]
		}
		if went != finger || way.finger() != finger {
			t.Errorf("to see what is %s the finger went %s and is kept as %s", way, went, way.finger())
		}
	}
}
