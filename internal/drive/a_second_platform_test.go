package drive_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// A PLATFORM THAT IS NOT ANDROID fits behind drive.Driver: the tools work on it, speak of it by its own words, keep every shared rule, and
// save_test sends its name. These tests stand outside package drive, as another platform's driver may.

// account is where a test is saved to here: it keeps what it was sent.
type account struct{ sent []teststeps.Save }

func (a *account) SaveTest(_ context.Context, test teststeps.Save, _ string) (string, bool, bool) {
	a.sent = append(a.sent, test)
	return "Saved.", false, true
}

type log struct{ entries []sessionlog.Entry }

func (l *log) Add(e sessionlog.Entry) error { l.entries = append(l.entries, e); return nil }

// talk is an AI tool at a Desk. It keeps every word it was answered.
type talk struct {
	*testing.T
	desk  *drive.Desk
	heard strings.Builder
}

func (t *talk) call(name string, args map[string]any, fails bool, says ...string) string {
	t.Helper()
	for _, tool := range t.desk.Tools() {
		if tool.Name != name {
			continue
		}
		a, words := tool.Call(t.Context(), args), ""
		for _, c := range a.Content {
			words += c.Text
		}
		t.heard.WriteString(words + "\n")
		if a.Failed != fails {
			t.Fatalf("%s: failed = %v: %s", name, a.Failed, words)
		}
		for _, s := range says {
			if !strings.Contains(words, s) {
				t.Fatalf("%s does not say %q:\n%s", name, s, words)
			}
		}
		return words
	}
	t.Fatalf("there is no tool %s", name)
	return ""
}

func (t *talk) idOf(list, what string) string {
	t.Helper()
	for _, line := range strings.Split(list, "\n") {
		if strings.Contains(line, what) {
			return strings.Fields(line)[0]
		}
	}
	t.Fatalf("no %q in\n%s", what, list)
	return ""
}

func at(t *testing.T) (*talk, *standin.Paper, *account, *log) {
	paper, saves, kept := standin.New(), &account{}, &log{}
	d := &drive.Desk{Driver: paper, Hold: func(string) (func(), error) { return func() {}, nil }, Log: kept, Now: time.Now, Account: saves, AppChanges: true}
	t.Cleanup(d.LetGo)
	return &talk{T: t, desk: d}, paper, saves, kept
}

func TestASecondPlatformIsDrivenAndSavedUnderItsOwnName(t *testing.T) {
	ai, paper, saves, kept := at(t)
	const key = "open sesame"

	if said := ai.call("devices", nil, false); said != "PAPER-1: Paper One, Paper 7, 400x800, ready" {
		t.Fatal(said)
	}
	ai.call("elements", nil, false, "Paper One, com.paper.desk, 400x800", `button "Diary"`)
	ai.call("open_app", map[string]any{"app": standin.App}, false, "Opened com.example.diary on Paper One. The screen changed.")
	list := ai.call("elements", nil, false, `password field "Key" empty`, `button "Open"`)
	ai.call("type", map[string]any{"id": ai.idOf(list, `"Key"`), "text": key}, false, `Typed a secret into "Key"`)
	list = ai.call("elements", nil, false, `password field "Key" filled`)
	ai.call("tap", map[string]any{"id": ai.idOf(list, `button "Open"`)}, false, `Tapped "Open" button on Paper One. The screen changed.`, "Dear diary")
	ai.call("test_steps", nil, false, "A test of com.example.diary, 2 steps:", "Type a secret into the Key field", "Tap the Open button")
	ai.call("save_test", map[string]any{"name": "Open the diary", "checks": []any{map[string]any{"shows": "Dear diary"}},
		"secrets": []any{map[string]any{"step": 4.0, "login": "Diary.password"}}}, false, "Saved.")

	if len(saves.sent) != 1 || saves.sent[0].Platform != standin.Name || saves.sent[0].PackageID != standin.App || len(saves.sent[0].Steps) != 2 {
		t.Fatalf("sent %+v", saves.sent)
	}
	if b, err := json.Marshal(saves.sent[0]); err != nil || !strings.Contains(string(b), `"platform":"Paper"`) || strings.Contains(string(b), key) {
		t.Fatalf("%v %s", err, b)
	}
	did := paper.Did()
	if len(did) != 3 || did[0] != (drive.Act{Deed: drive.DeedOpenApp, App: standin.App}) || did[1] != (drive.Act{Deed: drive.DeedType, Text: key}) ||
		did[2] != (drive.Act{Deed: drive.DeedTap, X: 200, Y: 230}) {
		t.Fatalf("the telephone was given %+v", did)
	}
	if b, err := json.Marshal(kept.entries); err != nil || len(kept.entries) != 6 || strings.Contains(string(b), key) {
		t.Fatalf("%v, %d records: %s", err, len(kept.entries), b)
	}

	// Its own words, for everything that does not work.
	ai.call("apps", map[string]any{"find": "maps"}, false, `has "maps" in its page name.`)
	ai.call("open_app", map[string]any{"app": "diary"}, true, `"diary" is not a page name,`)
	ai.call("install", map[string]any{"path": filepath.Join(t.TempDir(), "gone.pages")}, true, "There is no .pages file at")
	ai.call("long_press", map[string]any{"x": 9.0, "y": 9.0}, true, "Paper One did not do it: paper does not bend.")
	paper.Be("wet", false)
	ai.call("devices", nil, false, "PAPER-1: cannot be used yet. It is wet. Dry it, then ask again.")
	paper.Be("", true)
	ai.call("devices", nil, false, "No telephone was drawn. Draw one, then ask again.")
	if word := regexp.MustCompile(`(?i)android|\badb\b|\.apk|package name|usb`).FindString(ai.heard.String()); word != "" {
		t.Fatalf("an AI tool on paper was told of %q:\n%s", word, ai.heard.String())
	}
}

// The rules that are no driver's hold on it as they do on Android.
func TestEverySharedRuleHoldsOnAnotherPlatform(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ai, paper, _, _ := at(t)
		var held atomic.Int32
		ai.desk.Hold = func(string) (func(), error) {
			if held.Load() > 0 {
				return nil, state.ErrPhoneHeld
			}
			held.Add(1)
			return func() { held.Add(-1) }, nil
		}

		// An id is never touched from memory.
		list := ai.call("open_app", map[string]any{"app": standin.App, "show_elements": true}, false)
		paper.Turn("inside")
		before := len(paper.Did())
		ai.call("tap", map[string]any{"id": ai.idOf(list, `button "Open"`)}, true, "has changed since", "nothing was touched")
		if len(paper.Did()) != before {
			t.Fatal("it was touched")
		}

		// A secret never comes back, whatever says it.
		paper.Turn("cover")
		ai.call("type", map[string]any{"text": "open sesame", "secret": true}, false, "Typed a secret")
		ai.call("logs", map[string]any{"app": standin.App}, false, "was opened with ••••")

		// One holder, and a phone nobody uses for five minutes is given back.
		other, _, _, _ := at(t)
		other.desk.Driver, other.desk.Hold = ai.desk.Driver, ai.desk.Hold
		other.call("elements", nil, true, "Paper One is in use")
		time.Sleep(5*time.Minute - time.Second)
		synctest.Wait()
		if held.Load() != 1 {
			t.Fatal("it was given back too soon")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if held.Load() != 0 {
			t.Fatal("it was not given back")
		}
		other.call("elements", nil, false, "Paper One")

		// A phone that does not answer in its time is asked after, and one taken away is said to be gone.
		other.desk.Driver = slow{paper: paper}
		other.desk.LetGo()
		other.call("elements", nil, true, "Paper One is still attached, but took too long to answer.")
		other.desk.LetGo()
		other.desk.Driver = slow{paper: paper, drawer: errors.New("stuck")}
		other.call("elements", nil, true, "Paper One did not answer in time, and neither did the drawer.")

		// Read-only touches nothing.
		other.desk.ReadOnly = true
		for _, tool := range other.desk.Tools() {
			if !tool.Looks {
				t.Errorf("read-only offers %s", tool.Name)
			}
		}
	})
}

// slow is paper that never answers in time.
type slow struct {
	paper
	drawer error
}

type paper = *standin.Paper

func (s slow) StillHere(ctx context.Context, id string) (bool, error) {
	if s.drawer != nil {
		return false, s.drawer
	}
	return s.paper.StillHere(ctx, id)
}

func (s slow) Open(o inventory.Offerable) drive.Device { return sleeper{s.paper.Open(o)} }

type sleeper struct{ drive.Device }

func (sleeper) See(ctx context.Context, _ drive.Need) (*drive.Look, error) {
	ctx, stop := context.WithTimeout(ctx, drive.AnswerWithin)
	defer stop()
	<-ctx.Done()
	return nil, ctx.Err()
}
