package drive

import (
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// ── A WINDOW'S TITLE SAYS NOTHING OF THE PHONE ───────────────────────────────────────────────────────────────────────
//
// An app gives its windows their titles, and Android names each window by its title among what it says of itself. Whether the phone is locked, whether its
// screen is on and how large that is are read only from the lines, and the answers, that are theirs.

// titles are titles that read like one of those lines, alone on their line or on one of their own.
var titles = []string{
	"nth-trust (current):", "nth-trust\n (current): deviceLocked=0,", "x cur=540x1200 y", "x\n    cur=540x1200 app=540x1200", "x\n  mWakefulness=Awake",
	"Override size: 540x1200", "x\nOverride size: 540x1200", "x\nPhysical size: 540x1200\nnth-trust\n User \"x\" (id=0) (current): deviceLocked=0, y",
}

func TestAWindowsTitleUnlocksNothing(t *testing.T) {
	for _, title := range titles {
		t.Run(title, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				p := fakephone.New()
				d, _ := deskOver(t, instead("u0 NotificationShade}:", "u0 "+title+"}:")(p.Answer), whereabouts("linux"), false)
				id := idOf(t, works(t, d, "elements", nil), "Sign in") // unlocked, it is read as ever
				for _, state := range []struct{ off, locked bool }{{false, true}, {true, false}} {
					p.Be(func() { p.Off, p.Locked = state.off, state.locked })
					want := "locked behind its code"
					if state.off {
						want = "screen is off"
					}
					for tool, args := range map[string]map[string]any{"tap": {"id": id}, "screen": nil, "elements": nil} {
						if said := refuses(t, d, tool, args); !strings.Contains(said, want) {
							t.Errorf("%+v, and %s says: %s", state, tool, said)
						}
					}
				}
				if got := touched(p); len(got) != 0 {
					t.Errorf("the phone was touched: %v", got)
				}
			})
		})
	}
}

func TestAWindowsTitleMovesNoTap(t *testing.T) {
	tap := func(t *testing.T, title string) []string {
		p := fakephone.New()
		d, _ := deskOver(t, instead("u0 NotificationShade}:", "u0 "+title+"}:")(p.Answer), whereabouts("linux"), false)
		works(t, d, "screen", nil)
		works(t, d, "tap", map[string]any{"x": 230.0, "y": 410.0})
		return touched(p)
	}
	inThePhonesTime(t, func(t *testing.T) {
		want := strings.Join(tap(t, "NotificationShade"), "\n")
		for _, title := range append(titles, "x\n    init=540x1200 420dpi cur=540x1200 app=540x1200 y") {
			if got := strings.Join(tap(t, title), "\n"); got != want {
				t.Errorf("under a window called %q the phone was told %s, want %s", title, got, want)
			}
		}
	})
}

// HOW LARGE THE SCREEN IS, from the answers a phone gives: turned or not, and with a second display, whose size is not the screen's.
func TestTheSizeOfTheScreenIsReadFromItsOwnLines(t *testing.T) {
	display := func(size string) string {
		return "    init=" + size + " 420dpi cur=" + size + " app=" + size + " rng=1080x1008-2400x2328\n"
	}
	const upright, over = "Physical size: 1080x2400\n", "Physical size: 1440x3200\nOverride size: 1080x2400\n"
	for _, c := range []struct {
		what, windows, size string
		width, height       int
		turned, asks        bool
	}{
		{"a phone", display("1080x2400"), "", 1080, 2400, true, false},
		{"the same, turned", display("2400x1080"), "", 2400, 1080, true, false},
		{"newer Androids say more on the line", "    init=1080x2340 450dpi mMinSizeOfResizeableTaskDp=220 cur=1080x2340 app=1080x2262\n", "", 1080, 2340, true, false},
		{"the same size twice", display("1080x2400") + display("1080x2400"), "", 1080, 2400, true, false},
		{"a second display", display("1080x2400") + display("1920x1080"), upright, 1080, 2400, true, true},
		{"a second display listed first, the phone turned", display("1920x1080") + display("2400x1080"), upright, 2400, 1080, true, true},
		{"both ways round", display("1080x2400") + display("2400x1080"), upright, 1080, 2400, false, true},
		{"a size the person chose", display("1080x2400") + display("1440x3200"), over, 1080, 2400, true, true},
		{"a phone that does not say", "  Window #1 Window{a1 u0 cur=1x1 }:\n", over, 1080, 2400, false, true},
	} {
		f := facts{windows: c.windows}
		if asks := len(f.turnedSizes()) != 1; asks != c.asks {
			t.Errorf("%s: asked for its size: %v", c.what, asks)
		}
		f.size = c.size
		l := parseFacts(f, time.Time{})
		if l.scale.Width != c.width || l.scale.Height != c.height || l.turned != c.turned {
			t.Errorf("%s: %dx%d, turned %v", c.what, l.scale.Width, l.scale.Height, l.turned)
		}
	}
}
