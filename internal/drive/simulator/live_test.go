//go:build darwin

package simulator

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// watched is the Driver, and the hand it gave last, so that a test can type through the helper itself.
type watched struct {
	*Driver
	hand *hand
}

func (w *watched) Open(o inventory.Offerable) drive.Device {
	w.hand = w.Driver.Open(o).(*hand)
	return w.hand
}

// LIVE, ON ONE SIMULATOR A PERSON MADE FOR IT, with an app on it whose first page has a password field. It skips everywhere else:
//
//	NTH_AGENT_LIVE_SIMULATOR=<the id of an open simulator> NTH_AGENT_LIVE_APP=<the app's bundle id> \
//		go test ./internal/drive/simulator -run TestLive -v -count=1 -timeout 20m
//
// A password is typed there through the helper, not through a tool, and looked for in every picture, in what elements and logs answer, and in
// what the agent keeps. Where a look has nothing to find, the same look is taken where there is something, so a check that sees nothing fails.
func TestLiveAPasswordIsInNoPictureAndNoLog(t *testing.T) {
	udid, app := os.Getenv("NTH_AGENT_LIVE_SIMULATOR"), os.Getenv("NTH_AGENT_LIVE_APP")
	if udid == "" || app == "" {
		t.Skip("NTH_AGENT_LIVE_SIMULATOR and NTH_AGENT_LIVE_APP name no simulator and no app")
	}
	helper := simhelper.New(t.TempDir(), "live")
	driver := &watched{Driver: &Driver{Mac: Here(helper)}}
	ai := &talk{T: t, driver: driver.Driver}
	ai.desk = &drive.Desk{Driver: driver, Only: []string{udid}, Hold: state.HoldPhone, Log: &ai.log, Now: time.Now}
	t.Cleanup(func() { ai.desk.LetGo(); driver.Close() })
	for {
		said, failed := ai.call("elements", nil)
		if !failed {
			break
		}
		if !strings.HasSuffix(said, "Then ask again.") && !strings.HasSuffix(said, "Ask again in half a minute.") {
			t.Fatal(said)
		}
		t.Log(said)
	}
	h := driver.hand
	run, err := h.ready(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := helper.Simctl(t.Context(), "launch", "--terminate-running-process", udid, app); err != nil {
		t.Fatal(err)
	}

	// ── the field, and a hand in it ──
	session, err := h.ask(t.Context(), run, "", http.MethodPost, "/session", map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{}}})
	if err != nil {
		t.Fatal(err)
	}
	var field *screen.Node
	for until := time.Now().Add(30 * time.Second); field == nil && time.Now().Before(until); {
		l, err := h.See(t.Context(), drive.NeedsElements)
		if err != nil {
			t.Fatal(err)
		}
		if l.App != app || l.Tree == nil {
			continue
		}
		for _, n := range l.Tree.Nodes {
			if n.Password && !n.Box.Empty() {
				field = n
			}
		}
	}
	if field == nil {
		t.Fatal("the app shows no password field")
	}
	x, y := field.Box.Center()
	tap := map[string]any{"actions": []any{map[string]any{"type": "pointer", "id": "finger", "parameters": map[string]any{"pointerType": "touch"}, "actions": []any{
		map[string]any{"type": "pointerMove", "duration": 0, "x": float64(x) / h.measured(t.Context(), nil).scale, "y": float64(y) / h.measured(t.Context(), nil).scale},
		map[string]any{"type": "pointerDown"}, map[string]any{"type": "pause", "duration": 80}, map[string]any{"type": "pointerUp"}}}}}
	if _, err := h.ask(t.Context(), run, "", http.MethodPost, "/session/"+session+"/actions", tap); err != nil {
		t.Fatal(err)
	}
	typed := func(text string) {
		t.Helper()
		if _, err := h.ask(t.Context(), run, "", http.MethodPost, "/session/"+session+"/wda/keys", map[string]any{"value": []string{text}}); err != nil {
			t.Fatal(err)
		}
	}

	// ── every picture, from each letter on ──
	const letters, whole = "QkWM", "Wq4-live-Zx9"
	where := image.Rect(field.Box.X1, field.Box.Y1, field.Box.X2, field.Box.Y2)
	pictures, shown, without, seen := 0, 0, 0, 0
	look := func() {
		t.Helper()
		shot, err := h.photograph(t.Context(), run)
		if err != nil {
			t.Fatal(err)
		}
		if pictures++; ink(shot.image, where) > 0 {
			shown++
		}
	}
	for _, letter := range strings.Split(letters, "") {
		typed(letter)
		control := make(chan image.Image, 1)
		go func() { control <- withoutTheHelper(t, udid) }()
		for until := time.Now().Add(700 * time.Millisecond); time.Now().Before(until); {
			look()
		}
		if without++; ink(<-control, where) > 0 {
			seen++
		}
	}
	for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
		look()
	}
	t.Logf("%d of the helper's %d pictures show something in the password field; %d of %d taken without it do", shown, pictures, seen, without)
	if shown > 0 || pictures < 40 {
		t.Error("a picture of the helper's shows something of a password, or too few were taken")
	}
	if seen == 0 {
		t.Error("the check finds nothing where there is something to find")
	}

	// ── what the tools answer ──
	typed(whole)
	said, _ := ai.call("elements", nil)
	if !strings.Contains(said, `= "••••"`) || strings.Contains(said, whole) {
		t.Errorf("elements:\n%s", said)
	}
	if said, failed := ai.call("screen", nil); failed || len(ai.images) != 1 {
		t.Errorf("screen: %s", said)
	} else if img, err := jpeg.Decode(bytes.NewReader(ai.images[0])); err != nil {
		t.Error(err)
	} else {
		s := screen.ScaleOf(h.size.width, h.size.height)
		box := s.ToPicture(field.Box)
		if n := ink(img, image.Rect(box.X1+2, box.Y1+2, box.X2-2, box.Y2-2)); n > 0 {
			t.Errorf("the field is not painted over: %d points", n)
		}
	}
	logs, failed := ai.call("logs", map[string]any{"app": app, "lines": 200.0})
	if failed || strings.Contains(logs, whole) {
		t.Errorf("logs:\n%s", logs)
	}
	everybody, err := helper.Simctl(t.Context(), "spawn", udid, "log", "show", "--style", "ndjson", "--last", "3m", "--info", "--debug", "--predicate",
		"eventMessage CONTAINS '"+whole+"'")
	if err != nil {
		t.Fatal(err)
	}
	processes, err := h.at.(*aSimulator).processes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, here := 0, 0
	for line := range strings.Lines(string(everybody)) {
		var e struct {
			ProcessID    int
			EventMessage string
		}
		if json.Unmarshal([]byte(line), &e) != nil || !strings.Contains(e.EventMessage, whole) {
			continue
		}
		if e.ProcessID == processes[app] {
			here++
		} else {
			elsewhere++
		}
	}
	t.Logf("the simulator's log has the password on %d lines of other processes, and on %d of the app's", elsewhere, here)
	if here > 0 {
		t.Error("the app's own process logged the password")
	}
	if b, err := json.Marshal(ai.log); err != nil || strings.Contains(string(b), whole) {
		t.Errorf("the agent kept the password: %v", err)
	}

	// ── and nothing is left ──
	ai.desk.LetGo()
	if _, err := helper.Simctl(t.Context(), "get_app_container", udid, simhelper.BundleID); err == nil {
		t.Error("the helper is still on the simulator")
	}
}

// ink is how many points of where are unlike most of it: none in an empty field.
func ink(img image.Image, where image.Rectangle) int {
	count := map[[3]uint32]int{}
	at := func(x, y int) [3]uint32 { r, g, b, _ := img.At(x, y).RGBA(); return [3]uint32{r >> 8, g >> 8, b >> 8} }
	for y := where.Min.Y; y < where.Max.Y; y++ {
		for x := where.Min.X; x < where.Max.X; x++ {
			count[at(x, y)]++
		}
	}
	var most [3]uint32
	for c, n := range count {
		if n > count[most] {
			most = c
		}
	}
	unlike := 0
	for c, n := range count {
		for i := range c {
			if d := int(c[i]) - int(most[i]); d > 40 || d < -40 {
				unlike += n
				break
			}
		}
	}
	return unlike
}

// withoutTheHelper is a picture Xcode's own tool takes of the simulator.
func withoutTheHelper(t *testing.T, udid string) image.Image {
	path := filepath.Join(t.TempDir(), "without.png")
	if out, err := exec.CommandContext(t.Context(), "/usr/bin/xcrun", "simctl", "io", udid, "screenshot", "--type=png", path).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	file, err := os.Open(path)
	if err != nil {
		t.Error(err)
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		t.Error(err)
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	return img
}
