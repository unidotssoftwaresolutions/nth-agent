package drive

import (
	"context"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// ── A WINDOW THAT COMES UP WHILE THE SCREEN IS READ ──────────────────────────────────────────────────────────────────
//
// Reading a screen takes a phone two seconds and more, and an app may ask for a permission meanwhile. What was read is then the app's, and what a finger
// touches is the question. The two are told apart by the window in front and the app the elements belong to: the screen is read once more, and nothing is
// touched that the AI tool did not mean.

// comesUp makes the phone change right after the next reading of its elements, as often as many says.
func comesUp(d *Desk, p *fakephone.Phone, many int, change func()) (left func() int) {
	asks := theAndroid(d).Ask
	theAndroid(d).Ask = func(ctx context.Context, q android.Question) ([]byte, error) {
		out, err := asks(ctx, q)
		if strings.Contains(q.Args[len(q.Args)-1], "uiautomator dump") {
			p.Be(func() {
				if many > 0 {
					many--
					change()
				}
			})
		}
		return out, err
	}
	return func() (n int) { p.Be(func() { n = many }); return n }
}

func TestNothingIsTouchedWhenAWindowCameUpDuringTheReading(t *testing.T) {
	const question = "On Pixel 8, com.google.android.permissioncontroller, which asks for a permission, came in front of com.example.shop while the screen was read, " +
		"so nothing was touched. Call elements to see what is there now."
	for _, c := range []struct {
		tool, screen, want string
		args               map[string]any
	}{
		{"tap", "permission", question, map[string]any{"id": "Sign in"}},
		{"tap", "permission", question, map[string]any{"x": 230.0, "y": 670.0}}, // where the question has its button
		{"long_press", "permission", question, map[string]any{"id": "Sign in"}},
		{"type", "permission", question, map[string]any{"id": "Email", "text": "ada"}},
		{"scroll", "permission", question, map[string]any{"direction": "down"}},
		{"tap", "crashed", strings.Replace(question, "com.google.android.permissioncontroller, which asks for a permission,", "a dialog of Android's own", 1), map[string]any{"id": "Sign in"}},
	} {
		t.Run(c.tool+" under "+c.screen, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				p := fakephone.New()
				d, _ := desk(t, p)
				list := works(t, d, "elements", nil)
				if what, ok := c.args["id"].(string); ok {
					c.args["id"] = idOf(t, list, what)
				}
				p.Be(func() { p.Playing = true }) // something moves, so that the screen is read again before it is touched
				left, before := comesUp(d, p, 1, func() { p.Screen = c.screen }), readings(p)
				if said := refuses(t, d, c.tool, c.args); said != c.want {
					t.Errorf("it says\n%s\nwant\n%s", said, c.want)
				}
				if left() != 0 || readings(p) != before+2 {
					t.Errorf("the screen was read %d times", readings(p)-before)
				}
				if got := touched(p); len(got) != 0 {
					t.Errorf("the phone was touched: %v", got)
				}
			})
		})
	}
}

// ONCE THE AI TOOL HAS READ THE QUESTION it can answer it, like any screen.
func TestAQuestionThatCameUpCanBeAnswered(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, _ := desk(t, p)
		p.Be(func() { p.Playing = true })
		comesUp(d, p, 1, func() { p.Screen = "permission" })
		list := works(t, d, "elements", nil, "Android is asking for a permission")
		works(t, d, "tap", map[string]any{"id": idOf(t, list, "While using")})
	})
}

// A FIELD IS TAPPED BEFORE ITS TEXT IS TYPED, and the question may come right then: the text is not typed into it.
func TestATextIsNotTypedIntoAWindowThatCameUp(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, _ := desk(t, p)
		id := idOf(t, works(t, d, "elements", nil), "Email")
		comesUp(d, p, 1, func() { p.Screen = "permission" })
		if said := refuses(t, d, "type", map[string]any{"id": id, "text": "ada"}); !strings.Contains(said, "so nothing was typed") {
			t.Errorf("it says %s", said)
		}
		p.Be(func() {
			if len(p.Typed) != 0 {
				t.Errorf("typed: %v", p.Typed)
			}
		})
	})
}

// AN ORDINARY SCREEN COSTS NO READING MORE: Android's question, its own dialogs, whose window has only a title and whose elements are another package's than
// the app under them, and a dialog of the app's own are each read once, and can be used.
func TestADialogThatStandsThereIsReadOnceAndUsed(t *testing.T) {
	own := fakephone.Node("android.widget.FrameLayout", "", "", "", "", "[90,900][990,1500]", shownText("", "Delete the basket?", "[90,900][990,1000]")+
		fakephone.Node(aPress, "", "Delete", "", `clickable="true"`, "[90,1200][990,1340]", ""))
	for _, c := range []struct{ what, screen, shown, focus, button string }{
		{"a question for a permission", "permission", "", "", "While using"},
		{"a crash", "crashed", "", "", "Close app"},
		{"the offer to keep a login", "keep", "", "", "Später"},
		{"the app's own dialog", "home", own, "", "Delete"},
		{"the app's own menu, whose window has a title of its own", "lobby", own, "PopupWindow:1a2b3c", "Delete"},
	} {
		for _, moves := range []bool{false, true} {
			t.Run(c.what, func(t *testing.T) {
				inThePhonesTime(t, func(t *testing.T) {
					p := fakephone.New()
					answers := answers(p.Answer)
					if c.focus != "" {
						answers = instead("mCurrentFocus=Window{a1b2c3 u0 com.example.shop/.MainActivity}", "mCurrentFocus=Window{a1b2c3 u0 "+c.focus+"}")(answers)
					}
					d, _ := deskOver(t, answers, whereabouts("linux"), false)
					p.Be(func() {
						p.Screen, p.Shown, p.Playing = c.screen, c.shown, moves
						if c.shown != "" {
							p.Screen = "lobby"
						}
					})
					id := idOf(t, works(t, d, "elements", nil), c.button)
					if n := readings(p); n != 1 {
						t.Errorf("it was read %d times", n)
					}
					works(t, d, "tap", map[string]any{"id": id})
				})
			})
		}
	}
}

// A SCREEN THAT NAMES TWO APPS FOR GOOD, as one app that shows another's inside its own window: the first look reads it twice, and every later one
// knows it. It can be used.
func TestAScreenThatNamesTwoAppsForGoodCanBeUsed(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, _ := deskOver(t, instead("u0 com.example.shop/.MainActivity}", "u0 com.example.host/.Frame}")(p.Answer), whereabouts("linux"), false)
		p.Be(func() { p.Playing = true })
		id := idOf(t, works(t, d, "elements", nil), "Sign in")
		if n := readings(p); n != 2 {
			t.Errorf("the first look read it %d times", n)
		}
		before := readings(p)
		works(t, d, "tap", map[string]any{"id": id})
		if n := readings(p) - before; n != 2 { // once before the tap, and once after it
			t.Errorf("the tap read it %d times", n)
		}
	})
}

// STILL TWO APPS after the second reading, and never seen so before: it is not touched.
func TestAScreenStillOfTwoAppsIsNotTouched(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		var other bool
		d, _ := deskOver(t, func(ctx context.Context, args []string, input string) ([]byte, error) {
			out, err := p.Answer(ctx, args, input)
			var now bool
			p.Be(func() { now = other })
			if now {
				out = []byte(strings.ReplaceAll(string(out), "u0 com.example.shop/.MainActivity}", "u0 com.example.other/.Panel}"))
			}
			return out, err
		}, whereabouts("linux"), false)
		id := idOf(t, works(t, d, "elements", nil), "Sign in")
		p.Be(func() { other = true })
		want := "On Pixel 8, com.example.other came in front of com.example.shop while the screen was read, so nothing was touched. Call elements to see what is there now."
		if said := refuses(t, d, "tap", map[string]any{"id": id}); said != want {
			t.Errorf("it says %s", said)
		}
		if got := touched(p); len(got) != 0 {
			t.Errorf("the phone was touched: %v", got)
		}
	})
}
