package drive

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// readings is how often the phone's elements were read, the slow part of every step.
func readings(p *fakephone.Phone) int {
	n := 0
	for _, line := range ran(p) {
		if strings.Contains(line, "uiautomator dump") {
			n++
		}
	}
	return n
}

// ── what a picture saves ─────────────────────────────────────────────────────────────────────────────────────────────

func TestAnActionOnAKnownScreenReadsNothingAgain(t *testing.T) {
	for name, byName := range map[string]bool{"flags in one number": false, "flags by their names": true} {
		t.Run(name, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) { aKnownScreenIsNotReadAgain(t, byName) })
		})
	}
}

func aKnownScreenIsNotReadAgain(t *testing.T, byName bool) {
	p := fakephone.New()
	p.Focus, p.Names = "email", byName
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	if n := readings(p); n != 1 {
		t.Fatalf("elements read the screen %d times", n)
	}
	// The clock in the status bar is another one in each picture.
	works(t, d, "elements", nil)
	works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "Email"), "text": "ada"}, "The screen changed.")
	works(t, d, "press", map[string]any{"key": "back"}, "Pressed back on Pixel 8. The screen changed.", "In front now: com.google.android.apps.nexuslauncher")
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop}, "The screen changed.")
	if n := readings(p); n != 1 {
		t.Fatalf("the screen was read %d times, and once was enough", n)
	}
	// Another screen is read again, and so is one the elements are asked of.
	refuses(t, d, "tap", map[string]any{"id": idOf(t, list, "Email")}, "not on the latest list")
	works(t, d, "press", map[string]any{"key": "home", "show_elements": true}, "The screen changed.", `"Notes"`)
	if n := readings(p); n != 3 {
		t.Fatalf("%d readings, want 3", n)
	}
	// What each app opens is asked of a phone once.
	asked := 0
	works(t, d, "stop_app", map[string]any{"app": fakephone.Shop})
	for _, line := range ran(p) {
		if strings.Contains(line, "query-activities") {
			asked++
		}
	}
	if asked != 1 {
		t.Fatalf("the apps were listed %d times", asked)
	}
}

func TestAnActionThatDidNothingSaysSo(t *testing.T) { inThePhonesTime(t, anActionThatDidNothingSaysSo) }

func anActionThatDidNothingSaysSo(t *testing.T) {
	p := fakephone.New()
	p.Screen = "lobby"
	d, log := desk(t, p)
	works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"x": 1.0, "y": 1000.0}, "Nothing on the screen changed.")
	if c := log.entries[1].ScreenChanged; c == nil || *c {
		t.Fatal("kept as a change")
	}
	// A caret that blinks is no change; a letter is.
	p.Be(func() { p.Screen, p.Focus, p.Caret = "signin", "email", true })
	list := works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"x": 1.0, "y": 1000.0, "show_elements": true}, "Nothing on the screen changed.")
	works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "Email"), "text": "a"}, "The screen changed.")
	_ = list
}

// ── what it must never cost ──────────────────────────────────────────────────────────────────────────────────────────

// Each of these is a screen whose picture proves nothing, so it is read before and after, as it was before pictures were used.
func TestWhatAPictureCannotProveIsReadAgain(t *testing.T) {
	for name, make := range map[string]func(p *fakephone.Phone){
		"a window kept out of pictures": func(p *fakephone.Phone) { p.Secret = true },
		"one that says so by name":      func(p *fakephone.Phone) { p.Secret, p.Names = true, true },
		"a video":                       func(p *fakephone.Phone) { p.Playing = true },
		"no picture":                    func(p *fakephone.Phone) { p.NoPicture = true },
		"two displays":                  func(p *fakephone.Phone) { p.Displays = 1 },
	} {
		t.Run(name, func(t *testing.T) { inThePhonesTime(t, func(t *testing.T) { isReadAgain(t, make) }) })
	}
}

func isReadAgain(t *testing.T, make func(p *fakephone.Phone)) {
	p := fakephone.New()
	make(p)
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")}, `The screen changed. New: "Enter your password".`)
	works(t, d, "press", map[string]any{"key": "back"}, "The screen changed.")
	if n := readings(p); n != 5 {
		t.Fatalf("%d readings, want one for elements and two for each action", n)
	}
	refuses(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")}, "Call elements again.")
}

// A screen that was still sliding in as it was read is not taken for one that never holds still: the next step needs no reading.
func TestAScreenThatSettlesIsNotOneThatNeverDoes(t *testing.T) {
	inThePhonesTime(t, aScreenThatSettlesIsNotOneThatNeverDoes)
}

func aScreenThatSettlesIsNotOneThatNeverDoes(t *testing.T) {
	p := fakephone.New()
	p.Settles = true
	d, _ := desk(t, p)
	works(t, d, "elements", nil)
	works(t, d, "press", map[string]any{"key": "home", "show_elements": true}, "The screen changed.")
	n := readings(p)
	works(t, d, "open_app", map[string]any{"app": fakephone.Shop}, "The screen changed.")
	if readings(p) != n {
		t.Fatalf("%d readings more", readings(p)-n)
	}
}

// A video that begins where none was: the picture never holds still, and the elements are read instead of believing it.
func TestAVideoThatStartsIsNoProofOfAChange(t *testing.T) {
	inThePhonesTime(t, aVideoThatStartsIsNoProofOfAChange)
}

func aVideoThatStartsIsNoProofOfAChange(t *testing.T) {
	p := fakephone.New()
	p.Screen = "lobby"
	d, log := desk(t, p)
	works(t, d, "press", map[string]any{"key": "recents"}, "Nothing on the screen changed.") // nothing was read yet, and a picture is enough
	if n := readings(p); n != 0 {
		t.Fatalf("%d readings", n)
	}
	p.Be(func() { p.Playing = true })
	works(t, d, "press", map[string]any{"key": "recents"}, "What changed cannot be told: its screen never stops moving. Call elements to read it.")
	if log.entries[1].ScreenChanged != nil {
		t.Fatal("kept as if it were known")
	}
	works(t, d, "press", map[string]any{"key": "recents"}, "Nothing on the screen changed.") // by its elements, from now on
}

// Whatever changed behind the AI tool's back is seen before anything is touched, by one pixel of it.
func TestAKnownScreenIsNeverTrustedOnceItMoved(t *testing.T) {
	for name, c := range map[string]struct {
		change func(p *fakephone.Phone)
		says   string
	}{
		"another screen":   {func(p *fakephone.Phone) { p.Screen = "home" }, "has changed since"},
		"a dialog over it": {func(p *fakephone.Phone) { p.Screen = "permission" }, "has changed since"},
		"locked":           {func(p *fakephone.Phone) { p.Locked = true }, "locked behind its code"},
		"its screen off":   {func(p *fakephone.Phone) { p.Off = true }, "screen is off"},
	} {
		t.Run(name, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				p := fakephone.New()
				d, _ := desk(t, p)
				list := works(t, d, "elements", nil)
				id := idOf(t, list, "Sign in")
				p.Be(func() { c.change(p) })
				refuses(t, d, "tap", map[string]any{"id": id}, c.says)
				if got := touched(p); len(got) != 0 {
					t.Fatalf("touched: %v", got)
				}
			})
		})
	}
}

func TestWhatMovedOnAKnownScreenIsReadAgain(t *testing.T) {
	inThePhonesTime(t, whatMovedOnAKnownScreenIsReadAgain)
}

func whatMovedOnAKnownScreenIsReadAgain(t *testing.T) {
	// An error message came up: the button is still there, and is found on the new reading.
	p := fakephone.New()
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	p.Be(func() { p.Fields["error"] = "Try again later" })
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")})
	if n := readings(p); n != 2 {
		t.Fatalf("%d readings, want 2", n)
	}
	// Two alike, one of which moved: the picture says the screen is another one.
	p.Be(func() { p.Screen = "twins" })
	list = works(t, d, "elements", nil)
	second, _, _ := strings.Cut(strings.Split(list, "\n")[2], " ")
	p.Be(func() { p.Fields["banner"] = "Sale" })
	refuses(t, d, "tap", map[string]any{"id": second}, "Call elements again.")
}

// The same pixels with another window in front, or at another size, are another screen.
func TestTheSamePictureUnderAnotherWindowIsNotTheSameScreen(t *testing.T) {
	seen := &look{pic: "0 1 1 1 1 a", focus: "mCurrentFocus=A", tree: &screen.Tree{}, scale: screen.ScaleOf(1080, 2400)}
	for what, c := range map[string]struct {
		now   look
		known bool
	}{
		"the same":       {look{pic: seen.pic, focus: seen.focus, scale: seen.scale}, true},
		"another window": {look{pic: seen.pic, focus: "mCurrentFocus=B", scale: seen.scale}, false},
		"another size":   {look{pic: seen.pic, focus: seen.focus, scale: screen.ScaleOf(2400, 1080)}, false},
		"no proof":       {look{shown: seen.pic, focus: seen.focus, scale: seen.scale}, false},
	} {
		if (&droid{seen: seen}).recognise(&c.now); (c.now.tree != nil) != c.known {
			t.Errorf("%s: known = %v", what, c.now.tree != nil)
		}
	}
}

func TestAPhoneThatLetsNoComputerTouchItSaysWhichSwitch(t *testing.T) {
	inThePhonesTime(t, aPhoneThatLetsNoComputerTouchItSaysWhichSwitch)
}

func aPhoneThatLetsNoComputerTouchItSaysWhichSwitch(t *testing.T) {
	p := fakephone.New()
	p.Refuses = true
	d, log := desk(t, p)
	list := works(t, d, "elements", nil)
	refuses(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")}, `turn on "USB debugging (Security settings)"`)
	if log.entries[1].Step != nil {
		t.Fatal("a tap that was not done is kept as a step")
	}
}

// ── a picture with a password on it ──────────────────────────────────────────────────────────────────────────────────

func TestAProvenPictureIsPaintedWithoutReadingAgain(t *testing.T) {
	inThePhonesTime(t, aProvenPictureIsPaintedWithoutReadingAgain)
}

func aProvenPictureIsPaintedWithoutReadingAgain(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	works(t, d, "elements", nil)
	works(t, d, "screen", nil)
	if n := readings(p); n != 1 {
		t.Fatalf("%d readings: the picture has the sum of the screen that was read", n)
	}
	for _, line := range ran(p) {
		if strings.Contains(line, "screencap -p") {
			t.Fatal("a PNG was asked for, which takes a phone a second to make")
		}
	}
	p.Be(func() { p.Playing = true }) // the picture is never the one that was read, so where the password is, is read again after it
	before := readings(p)
	works(t, d, "screen", nil)
	if n := readings(p) - before; n != 2 {
		t.Fatalf("%d readings, want one before the picture and one after", n)
	}
}

// ── reading while the AI tool thinks ─────────────────────────────────────────────────────────────────────────────────

func TestTheScreenIsReadWhileTheAIToolThinks(t *testing.T) {
	inThePhonesTime(t, theScreenIsReadWhileTheAIToolThinks)
}

func theScreenIsReadWhileTheAIToolThinks(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	theAndroid(d).ReadAhead = true
	list := works(t, d, "elements", nil)
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")}, "The screen changed.")
	phone := droidOf(d)
	<-phone.ahead.done
	before := readings(p)
	if before != 2 {
		t.Fatalf("%d readings, want the first and the one made ahead", before)
	}
	list = works(t, d, "elements", nil, "Enter your password")
	if n := readings(p); n != before {
		t.Fatal("what was read ahead was read again")
	}
	// Read ahead, and then the screen moved on: it is worth nothing.
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Email")})
	<-phone.ahead.done
	p.Be(func() { p.Screen = "home" })
	works(t, d, "elements", nil, `"Notes"`)
	if n := readings(p); n != before+2 {
		t.Fatalf("%d readings, want %d", n, before+2)
	}
}

func TestACallWaitsForTheReadingUnderWay(t *testing.T) {
	inThePhonesTime(t, aCallWaitsForTheReadingUnderWay)
}

func aCallWaitsForTheReadingUnderWay(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	theAndroid(d).ReadAhead = true
	list := works(t, d, "elements", nil)
	real, slow := theAndroid(d).Ask, sync.Mutex{}
	theAndroid(d).Ask = func(ctx context.Context, q android.Question) ([]byte, error) {
		if strings.Contains(strings.Join(q.Args, " "), "uiautomator dump") {
			if !slow.TryLock() {
				t.Error("two readings at once")
				return nil, errors.New("already registered")
			}
			defer slow.Unlock()
			time.Sleep(60 * time.Millisecond)
		}
		return real(ctx, q)
	}
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")})
	works(t, d, "press", map[string]any{"key": "enter"}) // needs no elements, so it does not wait
	works(t, d, "elements", nil, "Enter your password")
	works(t, d, "press", map[string]any{"key": "home"})
	d.LetGo() // lets the reading end, so nothing of it stays on the phone
	if slow.TryLock() {
		slow.Unlock()
	} else {
		t.Fatal("the phone was given back while it was being read")
	}
}

// What an action leaves fading goes away while the screen is read, so that reading is proven by nothing: it is read once more ahead.
func TestWhatFadesAwayWhileItIsReadIsReadOnceMore(t *testing.T) {
	inThePhonesTime(t, whatFadesAwayWhileItIsReadIsReadOnceMore)
}

func whatFadesAwayWhileItIsReadIsReadOnceMore(t *testing.T) {
	p := fakephone.New()
	p.Screen, p.Fades = "settings", true
	d, _ := desk(t, p)
	theAndroid(d).ReadAhead = true
	works(t, d, "elements", nil, `"Connections"`)
	works(t, d, "scroll", map[string]any{"direction": "down"}, "The screen changed.")
	<-droidOf(d).ahead.done
	before := readings(p)
	if before != 3 {
		t.Fatalf("%d readings, want the first and two made ahead", before)
	}
	works(t, d, "elements", nil, `"Accessibility"`)
	if n := readings(p); n != before {
		t.Fatalf("%d readings after the two", n-before)
	}
}

// ── a caret that blinks ──────────────────────────────────────────────────────────────────────────────────────────────

// Both halves of a blink are one screen, for an action, for the list and for the picture; and nothing is read again for it.
func TestABlinkingCaretCostsNoReading(t *testing.T) { inThePhonesTime(t, aBlinkingCaretCostsNoReading) }

func aBlinkingCaretCostsNoReading(t *testing.T) {
	p := fakephone.New()
	p.Focus, p.Caret = "email", true
	d, _ := desk(t, p)
	list := works(t, d, "elements", nil)
	for range 7 { // each begins somewhere else in the blink
		works(t, d, "tap", map[string]any{"x": 1.0, "y": 1000.0}, "Nothing on the screen changed.")
		works(t, d, "screen", nil)
		list = works(t, d, "elements", nil)
	}
	works(t, d, "tap", map[string]any{"id": idOf(t, list, "Sign in")}, "The screen changed.")
	if n := readings(p); n != 1 {
		t.Fatalf("%d readings, and the screen was one", n)
	}
}

// A picture of a filled password field, taken while a caret blinks in it, is covered each time.
func TestASecretIsCoveredWhileTheCaretBlinks(t *testing.T) {
	inThePhonesTime(t, aSecretIsCoveredWhileTheCaretBlinks)
}

func aSecretIsCoveredWhileTheCaretBlinks(t *testing.T) {
	p := fakephone.New()
	p.Caret, p.ShowsField = true, true
	d, _ := desk(t, p)
	works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "password field"), "text": "correct horse"}, "The screen changed.")
	for range 7 {
		a := call(t, d, "screen", nil)
		if a.Failed || len(a.Content) != 2 {
			t.Fatal(words(a))
		}
		img, err := jpeg.Decode(bytes.NewReader(a.Content[1].Data))
		if err != nil {
			t.Fatal(err)
		}
		for y := 280; y < 360; y++ {
			for x := range img.Bounds().Dx() {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 150 && g>>8 < 90 && b>>8 < 90 {
					t.Fatalf("the password field shows at %d,%d", x, y)
				}
			}
		}
	}
}

// ── where the time goes ──────────────────────────────────────────────────────────────────────────────────────────────

func TestTheSessionKeepsWhereTheTimeWentAndTheAIToolIsNotTold(t *testing.T) {
	inThePhonesTime(t, theSessionKeepsWhereTheTimeWentAndTheAIToolIsNotTold)
}

func theSessionKeepsWhereTheTimeWentAndTheAIToolIsNotTold(t *testing.T) {
	p := fakephone.New()
	d, log := desk(t, p)
	said := works(t, d, "elements", nil)
	said += works(t, d, "tap", map[string]any{"id": idOf(t, said, "Sign in")})
	if strings.Contains(said, "picture") || strings.Contains(said, "facts") || strings.Contains(said, "ms") {
		t.Fatalf("the AI tool was told: %s", said)
	}
	for i, want := range [][]string{{"read", "facts", "picture"}, {"offered", "facts", "picture", "act"}} {
		asked := map[string]bool{}
		for _, a := range log.entries[i].Asked {
			asked[a.What] = true
		}
		for _, what := range want {
			if !asked[what] {
				t.Errorf("call %d keeps no %q: %s", i, what, asJSON(t, log.entries[i].Asked))
			}
		}
	}
	if len(log.entries[1].Asked) > entriesMost || log.entries[1].Asked[0].TookMs < 0 {
		t.Fatalf("%s", asJSON(t, log.entries[1].Asked))
	}
	w, began := &stopwatch{}, time.Now()
	for i := range 40 {
		at := began.Add(time.Duration(i) * time.Second)
		keep(timing(context.Background(), w), took{what: "picture", began: at, ended: at.Add(time.Millisecond)})
	}
	if n := len(w.since(began)); n != entriesMost {
		t.Fatalf("%d entries kept of one call", n)
	}
}

// ── a real phone's screens, in a real phone's time ───────────────────────────────────────────────────────────────────

// THE FIRST LIVE TESTS, again: what took two whole readings a step on the phone took no time at all on a stand-in that answered at once, so
// nobody saw it here. This one takes as long as that phone did, on the phone's own clock, and a step that reads the screen again is too slow to pass.
func TestAStepIsQuickOnAPhoneThatTakesItsTime(t *testing.T) {
	inThePhonesTime(t, aStepIsQuickOnAPhoneThatTakesItsTime)
}

func aStepIsQuickOnAPhoneThatTakesItsTime(t *testing.T) {
	p := fakephone.New()
	p.Screen, p.Paced, p.Settles, p.Caret, p.Fades = "settings", true, true, true, true
	d, _ := desk(t, p)
	theAndroid(d).ReadAhead = true
	thinks := func() {
		if a := droidOf(d).ahead; a != nil {
			<-a.done
		}
	}
	// A reading takes 2.4 s, and a step that needed one before and one after could not be quicker than both.
	most := 2 * fakephone.Pace["read"]
	step := func(tool string, args map[string]any, says ...string) string {
		t.Helper()
		thinks()
		began := time.Now()
		said := works(t, d, tool, args, says...)
		took := time.Since(began)
		t.Logf("%-9s %5d ms", tool, took.Milliseconds())
		if took >= most {
			t.Errorf("%s took %v", tool, took)
		}
		return said
	}
	works(t, d, "elements", nil)
	step("scroll", map[string]any{"direction": "down"}, "The screen changed.")
	step("elements", nil, `"Accessibility"`)
	step("tap", map[string]any{"x": 230.0, "y": 898.0}, "The screen changed.") // the search box
	step("type", map[string]any{"id": idOf(t, step("elements", nil), "field"), "text": "hello"}, "The screen changed.")
	step("screen", nil)
	step("press", map[string]any{"key": "home"}, "The screen changed.")
}

// ROWS WITH A TITLE AND A LINE UNDER IT, on a screen recorded from a real phone: the step is kept by the title, which stays, and not by
// the network's name under it, and its words say the same element.
func TestARowIsKeptByItsTitleOnARealScreen(t *testing.T) {
	inThePhonesTime(t, aRowIsKeptByItsTitleOnARealScreen)
}

func aRowIsKeptByItsTitleOnARealScreen(t *testing.T) {
	p := fakephone.New()
	p.Screen = "connections"
	d, log := desk(t, p)
	list := works(t, d, "elements", nil, "Example Wi-Fi")
	for _, title := range []string{"Wi-Fi", "Bluetooth", "Flight mode", "Data usage", "More connection settings"} {
		works(t, d, "tap", map[string]any{"id": idOf(t, list, `item "`+title)})
		s := log.entries[len(log.entries)-1].Step
		if s == nil || s.Selector != "text="+title || s.Instruction != "Tap "+title || !s.Unique {
			t.Errorf("%s is kept as %s", title, asJSON(t, s))
		}
	}
	for _, e := range log.entries[1:] {
		if strings.Contains(string(asJSON(t, e.Step)), "Example") {
			t.Fatalf("the network's name is in a step: %s", asJSON(t, e.Step))
		}
	}
}

// ── is it all on the picture? ────────────────────────────────────────────────────────────────────────────────────────

func TestWhichWindowsAPictureLeavesOut(t *testing.T) {
	const display = "Display 4619827259835644672 (HWC display 0): port=0\n"
	window := func(flags, seen string) string {
		return "  Window #3 Window{a1 u0 x}:\n    mAttrs={(0,0)(fillxfill)\n      fl=" + flags + "\n      pfl=NO_MOVE_ANIMATION}\n    isOnScreen=true\n" + seen
	}
	plain, shown, unseen := window("LAYOUT_IN_SCREEN HARDWARE_ACCELERATED", "    isVisible=true\n"), "    isVisible=true\n", "    isVisible=false\n"
	for _, c := range []struct {
		what, said string
		want       bool
	}{
		{"nothing kept out", display + plain, true},
		{"a secure window that is seen", display + plain + window("LAYOUT_IN_SCREEN SECURE HARDWARE_ACCELERATED", shown), false},
		{"the same, first and last of its flags", display + plain + window("SECURE", shown) + plain, false},
		{"a secure window behind", display + window("LAYOUT_IN_SCREEN SECURE}", unseen) + plain, true},
		{"one that does not say whether it is seen", display + plain + window("LAYOUT_IN_SCREEN SECURE", ""), false},
		{"flags in one number, as most phones write them", display + window("81810100", shown) + window("#1810100", shown), true},
		{"a secure window in a number", display + window("81810100", shown) + window("81812100", shown), false},
		{"the same with the sign older phones put before it", display + window("#1812100", shown), false},
		{"a secure window behind, in a number", display + window("81810100", shown) + window("81842048", unseen), true},
		{"flags in neither", display + plain + window("81x10100", shown), false},
		{"no flags at all", display + plain + window("", shown), false},
		{"no window at all", display, false},
		{"no display named", plain, false},
		{"two displays", display + display + plain, false},
	} {
		displays, windows := "", c.said
		if at := strings.LastIndex(c.said, display) + len(display); at >= len(display) { // two answers of the phone's
			displays, windows = c.said[:at], c.said[at:]
		}
		if got := photographable(facts{displays: displays, windows: windows}); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
}

// ── the lines themselves, in a real shell ────────────────────────────────────────────────────────────────────────────

// A phone of 20 by 40 pixels whose status bar is 2 high, made of shell scripts. Its clock moves on with every picture.
func scripted(t *testing.T) (dir string, ask android.Asker) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the phone's shell is a POSIX one, and Windows has none to stand in for it")
	}
	dir = t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nD="+dir+"\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("wm", `echo "Physical size: 20x40"`)
	write("dumpsys", `case "$1" in
power) echo "  mWakefulness=Awake";;
trust) echo ' User "Owner" (id=0) (current): trustState=UNTRUSTED, deviceLocked=0, x=0';;
SurfaceFlinger) echo "Display 46 (HWC display 0): port=0";;
window) echo "    init=20x40 420dpi cur=20x40 app=20x40
      InsetsSource id=7 type=statusBars frame=[0,0][20,2] visible=true flags=
  Window #1 Window{a1 u0 com.example.shop/.Main}:
      fl=LAYOUT_IN_SCREEN $(cat $D/flag)
    isVisible=true
  mCurrentFocus=Window{a1 u0 com.example.shop/.Main}";;
esac`)
	// An eager uiautomator writes before any picture is taken, however quick this computer is at either.
	write("screencap", `[ -e $D/eager ] && until [ -e $D/written ]; do sleep 0.01; done
[ -e $D/blind ] && exit 1
n=$(cat $D/clock); echo $((n+1)) > $D/clock
printf '\024\000\000\000\050\000\000\000\001\000\000\000\001\000\000\000%0160d%03040d' $n "$(cat $D/state)"`)
	write("uiautomator", `echo "<hierarchy rotation=\"0\"><node class=\"a\" package=\"com.example.shop\" text=\"page $(cat $D/state)\" bounds=\"[0,0][20,40]\"/></hierarchy>" > $2
ls -l $2 >> $D/modes
: > $D/written
echo "UI hierchary dumped to: $2"`)
	write("input", `[ -e $D/refuses ] && { echo "java.lang.SecurityException: INJECT_EVENTS"; exit 255; }
[ "$1" = tap ] && echo $2 > $D/state; exit 0`)
	write("now", `perl -MTime::HiRes=time -e 'printf "%.6f", time'`) // the phone's shell keeps the time itself, and this one may not
	if _, err := exec.LookPath("md5sum"); err != nil {
		write("md5sum", `echo "$(md5 -q)  -"`)
	}
	set := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("state", "1")
	set("clock", "1")
	set("flag", "HARDWARE_ACCELERATED")
	if err := os.Mkdir(filepath.Join(dir, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir, func(ctx context.Context, q android.Question) ([]byte, error) {
		// The second of stillness uiautomator waits for, on the phone's clock, which stands still while a program runs here: every picture
		// begun in it is done and told by its end.
		if _, err := os.Stat(filepath.Join(dir, "eager")); err != nil && strings.Contains(q.Args[3], "uiautomator dump") {
			time.Sleep(time.Second)
		}
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", strings.NewReplacer("/data/local/tmp", dir+"/tmp", "$EPOCHREALTIME", "$(now)").Replace(q.Args[3]))
		cmd.Env, cmd.Stdin = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH")), strings.NewReader(q.Input)
		return cmd.Output()
	}
}

func TestTheLinesDoOnAShellWhatTheySay(t *testing.T) {
	inThePhonesTime(t, theLinesDoOnAShellWhatTheySay)
}

func theLinesDoOnAShellWhatTheySay(t *testing.T) {
	dir, ask := scripted(t)
	ctx := context.Background()
	p := (&Android{Ask: ask, Now: time.Now}).open(inventory.Offerable{ID: "X"})
	set := func(name, value string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() *look {
		t.Helper()
		l, _, err := p.look(ctx, doing{}, nil)
		if err != nil || l.tree == nil || l.app != "com.example.shop" || l.scale.Height != 40 || l.off || l.locked {
			t.Fatalf("%v: %+v", err, l)
		}
		return l
	}

	first := read()
	if !strings.HasPrefix(first.pic, "160 20 40 1 1 ") || p.seen != first || p.skip() != 160 {
		t.Fatalf("the reading is not proven: %+v", first)
	}
	if now, err := p.glance(ctx, true, nil); err != nil || now.tree != first.tree || now.pic != first.pic {
		t.Fatalf("the same screen, under a later clock, is not known again: %v %+v", err, now)
	}

	after, did, err := p.carry(ctx, first, tapAt(2, 9), false)
	if err != nil || !did || after.pic == first.pic || after.pic == "" || p.seen != nil {
		t.Fatalf("a tap that changed the screen: %v %v %+v", err, did, after)
	}
	second := read()
	began := time.Now()
	if after, did, err = p.carry(ctx, second, doing{line: "input keyevent 4"}, false); err != nil || !did || after.pic != second.pic || p.seen != second {
		t.Fatalf("a key that changed nothing: %v %v %+v", err, did, after)
	}
	if watched := time.Since(began); watched < (watchedLong-1)*beat {
		t.Fatalf("that nothing changed was believed after %v", watched)
	}
	if after, did, err = p.look(ctx, tapAt(3, 9), nil); err != nil || !did || after.tree.Nodes[0].Text != "page 3" || after.pic == "" {
		t.Fatalf("a tap and a reading in one: %v %v %+v", err, did, after)
	}

	// What is typed arrives whole, and the sums after it are still taken.
	if _, did, err = p.carry(ctx, after, typing("a b"), false); err != nil || !did {
		t.Fatal(err)
	}

	set("refuses", "")
	var no Refused
	if _, did, err = p.carry(ctx, after, tapAt(2, 9), false); did || !errors.As(err, &no) || !strings.Contains(no.Said, "INJECT_EVENTS") {
		t.Fatalf("a tap the phone refused: did = %v, %v", did, err)
	}

	for _, c := range []struct{ name, value, why string }{
		{"flag", "SECURE", "a window kept out of pictures"},
		{"eager", "", "elements written before the picture was taken"},
		{"blind", "", "no picture"},
	} {
		_ = os.Remove(filepath.Join(dir, "written")) // by the readings before
		set(c.name, c.value)
		if l := read(); l.pic != "" || p.seen != nil {
			t.Fatalf("%s: proven by %q", c.why, l.pic)
		}
		if c.name == "flag" {
			set("flag", "HARDWARE_ACCELERATED")
		} else if err := os.Remove(filepath.Join(dir, c.name)); err != nil {
			t.Fatal(err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "tmp")); len(left) != 0 {
		t.Fatalf("left on the phone: %v", left)
	}
	// Each time, the file that held the elements was its owner's alone to read.
	modes, err := os.ReadFile(filepath.Join(dir, "modes"))
	if err != nil || len(modes) == 0 {
		t.Fatalf("nothing was noted of the file: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(modes)), "\n") {
		if !strings.HasPrefix(line, "-rw------- ") && !strings.HasPrefix(line, "-rw-------@ ") {
			t.Errorf("the file with the elements was %s", line)
		}
	}
}

// ── a phone that is slow, stuck or gone ──────────────────────────────────────────────────────────────────────────────

// A PHONE TEN TIMES SLOWER THAN THE ONE THE TIMES ARE FROM IS STILL A PHONE: every tool works on it, with a text of full length and on a
// screen that never stops moving, for which uiautomator takes ten seconds more.
func TestASlowPhoneIsStillAPhone(t *testing.T) { inThePhonesTime(t, aSlowPhoneIsStillAPhone) }

func aSlowPhoneIsStillAPhone(t *testing.T) {
	p := fakephone.New()
	p.Paced, p.Slow, p.Settles, p.Caret = true, 10, true, true
	d, _ := desk(t, p)
	theAndroid(d).ReadAhead = true
	works(t, d, "devices", nil, "ready")
	list := works(t, d, "elements", nil)
	works(t, d, "type", map[string]any{"id": idOf(t, list, "Email"), "text": strings.Repeat("a", typeMost)}, "The screen changed.")
	if d.phones[phoneID] == nil {
		t.Fatal("the phone was given back because one call took longer than it may lie idle")
	}
	works(t, d, "screen", nil)
	works(t, d, "press", map[string]any{"key": "home"}, "The screen changed.")
	works(t, d, "open_app", map[string]any{"app": fakephone.Settings}, "The screen changed.")
	works(t, d, "scroll", map[string]any{"direction": "down"}, "The screen changed.")
	works(t, d, "elements", nil, `"Accessibility"`)
	p.Be(func() { p.Screen = "moving" })
	works(t, d, "screen", nil, "Its elements cannot be read: its screen never stops moving.")
	refuses(t, d, "elements", nil, "never stops moving")
	// Its longest single answers fit on one twice as slow as that: half a minute, and ten seconds more for the moving screen.
	p.Be(func() { p.Slow = 20 })
	refuses(t, d, "elements", nil, "never stops moving")
	p.Be(func() { p.Screen = "lobby" })
	works(t, d, "elements", nil, `"Lobby"`)
}

// However slow its pictures are, a phone is never given more than a few at once, and one as quick as the measured phone is given no fewer.
func TestPicturesNeverPileUpOnASlowPhone(t *testing.T) {
	inThePhonesTime(t, picturesNeverPileUpOnASlowPhone)
}

func picturesNeverPileUpOnASlowPhone(t *testing.T) {
	for slow, want := range map[int]int{1: 3, 10: atOnce} {
		p := fakephone.New()
		p.Paced, p.Slow = true, slow
		d, _ := desk(t, p)
		answers := theAndroid(d).Ask
		var mu sync.Mutex
		var asked []context.Context // one that was cut short is under way no more
		most := 0
		theAndroid(d).Ask = func(ctx context.Context, q android.Question) ([]byte, error) {
			if strings.Contains(strings.Join(q.Args, " "), "md5sum") {
				ctx, done := context.WithCancel(ctx)
				defer done()
				mu.Lock()
				asked = slices.DeleteFunc(append(asked, ctx), func(c context.Context) bool { return c.Err() != nil })
				most = max(most, len(asked))
				mu.Unlock()
			}
			return answers(ctx, q)
		}
		works(t, d, "elements", nil)
		works(t, d, "tap", map[string]any{"x": 1.0, "y": 1000.0}, "Nothing on the screen changed.")
		if most != want {
			t.Errorf("%d times as slow: %d pictures at once, want %d", slow, most, want)
		}
	}
}

// What is said of a phone that did not answer is what adb says of it, and it is said before an AI tool stops waiting for the call.
func TestAPhoneThatDoesNotAnswerIsGoneOnlyWhenAdbSaysSo(t *testing.T) {
	inThePhonesTime(t, aPhoneThatDoesNotAnswerIsGoneOnlyWhenAdbSaysSo)
}

func aPhoneThatDoesNotAnswerIsGoneOnlyWhenAdbSaysSo(t *testing.T) {
	const toolsWait = time.Minute
	for _, tool := range []struct {
		name string
		args map[string]any
	}{{"elements", nil}, {"screen", nil}, {"press", map[string]any{"key": "home"}}} {
		for _, c := range []struct {
			what           string
			gone, adbStuck bool
			says, hush     string
		}{
			{"stuck", false, false, "is still attached, but took too long to answer.", "cable"},
			{"gone", true, false, "is no longer attached. Ask the person to check the cable", "still attached"},
			{"adb stuck too", false, true, "did not answer in time, and neither did adb. Check its cable", "still attached"},
		} {
			p := fakephone.New()
			d, _ := desk(t, p)
			works(t, d, "elements", nil)
			p.Be(func() { p.Silent = true })
			var adbStuck atomic.Bool
			asks := theAndroid(d).StillOffered
			theAndroid(d).StillOffered = func(ctx context.Context, serial string) (bool, error) {
				if adbStuck.Load() {
					<-ctx.Done()
					return false, ctx.Err()
				}
				return asks(ctx, serial)
			}
			time.AfterFunc(AnswerWithin/2, func() { // while it is being waited for
				adbStuck.Store(c.adbStuck)
				p.Be(func() { p.Gone = c.gone })
			})
			began := time.Now()
			said := refuses(t, d, tool.name, tool.args, c.says)
			if strings.Contains(said, c.hush) {
				t.Errorf("%s, %s: %s", tool.name, c.what, said)
			}
			if took := time.Since(began); took < AnswerWithin || took >= toolsWait {
				t.Errorf("%s, %s: said after %v", tool.name, c.what, took)
			}
		}
	}
}

// A phone in the list that answers nothing is not called ready.
func TestAPhoneThatAnswersNothingIsNotReady(t *testing.T) {
	inThePhonesTime(t, aPhoneThatAnswersNothingIsNotReady)
}

func aPhoneThatAnswersNothingIsNotReady(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	answers := theAndroid(d).Ask
	theAndroid(d).Ask = func(ctx context.Context, q android.Question) ([]byte, error) {
		p.Be(func() { p.Silent = true }) // it was known by then
		return answers(ctx, q)
	}
	if said := works(t, d, "devices", nil, "Pixel 8", "attached, but too slow to answer"); strings.Contains(said, "ready") {
		t.Fatal(said)
	}
}
