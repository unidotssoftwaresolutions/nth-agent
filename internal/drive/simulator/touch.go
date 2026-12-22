package simulator

import (
	"bytes"
	"context"
	"errors"
	"image"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── TOUCHING ─────────────────────────────────────────────────────────────────────────────────────────────────────────
//
// A finger, a key and a text go through the helper, as Apple's own test runner sends them: a finger is a standard touch action, in points.
// Opening, stopping, installing and removing an app need no helper: they are simctl's on a simulator, and devicectl's on a real iPhone.
//
// STILLNESS IS SEEN, NOT READ. After an act a picture is taken every 0.2 seconds until two are alike, and then the elements are read once. A
// picture costs some 70 ms and a reading 300 to 900; and a screen whose pages still slide can read alike twice. The helper's own waiting is
// off (quicken). TWO PICTURES ARE ALIKE ALSO WHEN ALL THAT CHANGED IS NARROWER THAN blinkMost: a caret blinks in a field that has the focus,
// and a list's scroll bar fades, and either kept a screen that stood still from ever being seen so. MEASURED on the sample app: the caret was
// a strip 6 pixels wide, and changed between 11 of 15 pictures in a row.
//
// ALL THAT STOPS, REMOVES OR CLEARS AN APP ON A SIMULATOR OR AN IPHONE IS IN THIS FILE, which only `mcp` reaches (held by a test in internal/capture).

const (
	stillEvery = 200 * time.Millisecond
	stillMost  = 30 // pictures: six seconds of a screen that never holds still
	blinkMost  = 6  // points: a caret is two wide, a scroll bar some four

	tapMs       = 50
	longPressMs = 1000 // iOS's own long press is half a second
	swipeMs     = 500
	// swipeRestMs: the finger stops before it is lifted. MEASURED: a list glides on for some 1.5 seconds all the same, whether the finger
	// moves for 0.2 or 0.5 seconds and rests for 0.15 or 0.5; stillness waits for it, so the elements read are where they stay.
	swipeRestMs = 150
)

// What iOS has no way to do, and what to do instead.
const (
	noBack    = "This screen has no back button. Tap what closes it, or open the app again."
	recents   = "An iPhone has no button for this. Open the app you want with open_app."
	wake      = "A simulator's screen does not turn off. If it looks black, open an app."
	clearData = "iOS cannot clear one app's data. Uninstall the app and install it again."
	noFocus   = "No field on %s has the focus, so enter was not pressed. Tap the field first."
)

// Do does act, waits until the screen holds still, and reads it once.
func (h *hand) Do(ctx context.Context, before *drive.Look, act drive.Act, _ bool) (*drive.Look, bool, error) {
	switch {
	case act.Deed == drive.DeedWake:
		return nil, false, drive.Sayf("%s", h.at.wake())
	case act.Deed == drive.DeedKey && act.Button == "recents":
		return nil, false, drive.Sayf(recents)
	}
	run, err := h.ready(ctx)
	if err != nil {
		return nil, false, err
	}
	needsTree := act.Deed == drive.DeedKey && (act.Button == "back" || act.Button == "enter")
	if before == nil || (needsTree && before.Tree == nil) { // nothing is known of the screen: it is read now
		if before, err = h.look(ctx, run, drive.NeedsElements, nil); err != nil {
			return nil, false, err
		}
	}
	if err := h.act(ctx, run, before, act); err != nil {
		return nil, false, err
	}
	still, moving, err := h.settle(ctx, run, int(math.Ceil(blinkMost*h.perPoint(ctx, run, before))))
	if err != nil {
		return nil, true, err
	}
	l, err := h.look(ctx, run, drive.NeedsElements, &still)
	if err != nil {
		return nil, true, err
	}
	if l.Moving = moving; !moving {
		l.Proof = still.mark
	}
	return l, true, nil
}

func (h *hand) act(ctx context.Context, run Helper, before *drive.Look, act drive.Act) error {
	h.mu.Lock()
	session := "/session/" + h.session
	h.mu.Unlock()
	finger := func(x, y, toX, toY, moveMs, holdMs int) error {
		perPoint := h.perPoint(ctx, run, before)
		at := func(v int) float64 { return math.Round(float64(v)/perPoint*10) / 10 }
		path := []map[string]any{{"type": "pointerMove", "duration": 0, "x": at(x), "y": at(y)}, {"type": "pointerDown", "button": 0}}
		if moveMs > 0 {
			path = append(path, map[string]any{"type": "pointerMove", "duration": moveMs, "x": at(toX), "y": at(toY)})
		}
		path = append(path, map[string]any{"type": "pause", "duration": holdMs}, map[string]any{"type": "pointerUp", "button": 0})
		_, err := h.ask(ctx, run, "touch", http.MethodPost, session+"/actions", map[string]any{"actions": []any{
			map[string]any{"type": "pointer", "id": "finger", "parameters": map[string]any{"pointerType": "touch"}, "actions": path}}})
		return err
	}
	keys := func(text string) error {
		_, err := h.ask(ctx, run, "keys", http.MethodPost, session+"/wda/keys", map[string]any{"value": []string{text}})
		return err
	}
	switch act.Deed {
	case drive.DeedTap:
		return finger(act.X, act.Y, act.X, act.Y, 0, tapMs)
	case drive.DeedLongPress:
		return finger(act.X, act.Y, act.X, act.Y, 0, longPressMs)
	case drive.DeedSwipe:
		return finger(act.X, act.Y, act.ToX, act.ToY, swipeMs, swipeRestMs)
	case drive.DeedType:
		// A delete and a forward delete for each character, so that the field is empty wherever its caret stood.
		text := strings.Repeat("\b\x7f", act.Erase) + act.Text
		if act.Enter {
			text += "\n"
		}
		return keys(text)
	case drive.DeedKey:
		switch act.Button {
		case "home":
			_, err := h.ask(ctx, run, "home", http.MethodPost, "/wda/homescreen", map[string]any{})
			return err
		case "enter":
			if focused(before.Tree) == nil {
				return drive.Sayf(noFocus, h.name)
			}
			return keys("\n")
		case "back":
			back := backButton(before.Tree)
			if back == nil {
				return drive.Sayf(noBack)
			}
			x, y := back.Box.Center()
			return finger(x, y, x, y, 0, tapMs)
		}
	case drive.DeedOpenApp:
		return h.at.open(ctx, act.App)
	case drive.DeedStopApp:
		return h.at.stop(ctx, act.App)
	}
	return drive.Refused{Said: "the agent has no way to do this here"}
}

// settle takes pictures until two are alike, and gives the last. moving says that none were in its time. narrow is blinkMost in pixels.
func (h *hand) settle(ctx context.Context, run Helper, narrow int) (still photo, moving bool, err error) {
	last, err := h.photograph(ctx, run)
	if err != nil {
		return photo{}, false, err
	}
	for range stillMost - 1 {
		select {
		case <-ctx.Done():
			return photo{}, false, ctx.Err()
		case <-time.After(stillEvery):
		}
		now, err := h.photograph(ctx, run)
		if err != nil {
			return photo{}, false, err
		}
		if now.mark == last.mark || alike(last.image, now.image, narrow) {
			return now, false, nil
		}
		last = now
	}
	return last, true, nil
}

// alike says whether two pictures differ, if at all, only in a strip narrower than narrow pixels.
func alike(a, b image.Image, narrow int) bool {
	pixels := func(img image.Image) (pix []byte, stride int) {
		switch img := img.(type) {
		case *image.NRGBA:
			return img.Pix, img.Stride
		case *image.RGBA:
			return img.Pix, img.Stride
		}
		return nil, 0
	}
	pa, stride := pixels(a)
	pb, strideB := pixels(b)
	if pa == nil || pb == nil || stride != strideB || a.Bounds() != b.Bounds() || len(pa) != len(pb) {
		return false
	}
	left, right := stride, -1
	for row := 0; row+stride <= len(pa); row += stride {
		ra, rb := pa[row:row+stride], pb[row:row+stride]
		if bytes.Equal(ra, rb) {
			continue
		}
		i := 0
		for ra[i] == rb[i] {
			i++
		}
		j := stride - 1
		for ra[j] == rb[j] {
			j--
		}
		left, right = min(left, i), max(right, j)
		if (right-left)/4 >= narrow {
			return false
		}
	}
	return true
}

// focused is the field the keyboard types into, nil when there is none.
func focused(t *screen.Tree) *screen.Node {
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

// backButton is the back button of the navigation bar that can be seen, nil when there is none. iOS names it BackButton, in every language.
func backButton(t *screen.Tree) *screen.Node {
	if t == nil {
		return nil
	}
	for _, n := range t.Nodes {
		if n.Class != "XCUIElementTypeButton" || n.ResourceID != "BackButton" || n.Box.Empty() || !n.Enabled {
			continue
		}
		for in := n.Parent; in != nil; in = in.Parent {
			if in.Class == "XCUIElementTypeNavigationBar" {
				return n
			}
		}
	}
	return nil
}

func (h *aSimulator) open(ctx context.Context, app string) error {
	_, err := h.simctl(ctx, "open", "launch", h.sim.UDID, app)
	return err
}

func (h *aSimulator) stop(ctx context.Context, app string) error {
	running, err := h.processes(ctx)
	if err != nil {
		return err
	}
	if _, runs := running[app]; !runs {
		return nil // simctl refuses to stop an app that does not run
	}
	_, err = h.simctl(ctx, "stop", "terminate", h.sim.UDID, app)
	return err
}

// Install puts the app at path on the device, over an older one. Installable has looked at it. iOS asks the person nothing.
func (h *hand) Install(ctx context.Context, path string) error { return h.at.install(ctx, path) }

func (h *hand) Uninstall(ctx context.Context, app string) error { return h.at.uninstall(ctx, app) }

func (h *aSimulator) install(ctx context.Context, path string) error {
	_, err := drive.Timed(ctx, "install", func() (string, error) {
		_, err := h.on.Mac.Simctl(ctx, "install", h.sim.UDID, path)
		return "", err
	})
	return err
}

func (h *aSimulator) uninstall(ctx context.Context, app string) error {
	_, err := drive.Timed(ctx, "uninstall", func() (string, error) {
		_, err := h.on.Mac.Simctl(ctx, "uninstall", h.sim.UDID, app)
		return "", err
	})
	return err
}

// stop ends app on an iPhone, by the number of the process that runs from its own folder.
func (p *anIPhone) stop(ctx context.Context, app string) error {
	return p.asked(ctx, "stop", func(ctx context.Context, run wda.Runner) error {
		folder, _, err := p.where(ctx, run, app)
		if err != nil || folder == "" {
			return err
		}
		return wda.EndIn(ctx, run, p.phone.UDID, folder)
	})
}

func (p *anIPhone) install(ctx context.Context, path string) error {
	_, err := drive.Timed(ctx, "install", func() (string, error) {
		return "", p.told(ctx, func(ctx context.Context, run wda.Runner) error {
			err := wda.Install(ctx, run, p.phone.UDID, path)
			var refused *wda.Refused
			if errors.As(err, &refused) && !refused.ForLock() && ctx.Err() == nil && p.away() == nil {
				return drive.Sayf(notTaken, drive.Clipped(filepath.Base(path), 80), p.name)
			}
			return err
		})
	})
	return err
}

func (p *anIPhone) uninstall(ctx context.Context, app string) error {
	return p.asked(ctx, "uninstall", func(ctx context.Context, run wda.Runner) error {
		return wda.Uninstall(ctx, run, p.phone.UDID, app)
	})
}

func (h *hand) ClearData(context.Context, string) error { return drive.Sayf(clearData) }
