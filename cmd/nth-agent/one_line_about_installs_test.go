package main

import (
	"context"
	"errors"
	"flag"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/liveview"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/render"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

var updateScreens = flag.Bool("update-devices", false, "rewrite the golden screens of devices under testdata")

// aHomeOfItsOwn gives the test an empty home, so nothing of whoever runs it is read.
func aHomeOfItsOwn(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for name, value := range map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": "", "APPDATA": filepath.Join(home, "roaming"), "LOCALAPPDATA": filepath.Join(home, "local")} {
		t.Setenv(name, value)
	}
	return home
}

// bare is a computer that nothing shows is for NthCase's runs: no Appium on it, and none answers. Nothing of this computer is asked.
func bare() doctor.Env {
	return doctor.Env{System: "linux", LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
		Run:          func(context.Context, string, ...string) (string, error) { return "", exec.ErrNotFound },
		DialTimeout:  func(string, string, time.Duration) (net.Conn, error) { return nil, errors.New("connection refused") },
		AppiumStatus: func(context.Context, string) error { return errors.New("connection refused") }}
}

// standIn is what the real probe says of the stand-in phone.
func standIn(t *testing.T) []inventory.Outcome {
	t.Helper()
	p := fakephone.New()
	o := android.Probe{Enabled: true, Run: func(ctx context.Context, args ...string) (string, error) {
		out, err := p.Answer(ctx, args, "")
		return string(out), err
	}}.Outcome(t.Context())
	if !o.HasCaveat() {
		t.Fatal("instrument guard: the probe has no note about installs")
	}
	return []inventory.Outcome{o}
}

// devicesScreen is what `devices` prints on that computer, from the probe to the screen.
func devicesScreen(t *testing.T, env doctor.Env) string {
	t.Helper()
	var out strings.Builder
	if err := render.StyledFor(&out, ui.Mode{}, env.Platforms, withInstallNoteForItsReaders(t.Context(), env, standIn(t)), nil); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

const installNote = "! Android: " + android.InstallMayAsk + "\n  → " + android.InstallMayAskDo + "\n"

func TestDevicesSaysInTwoLinesThatAnInstallMayWaitAndOnlyToWhoInstalls(t *testing.T) {
	aHomeOfItsOwn(t)
	runs := bare()
	runs.Platforms = platforms.Decision{By: platforms.Told, Android: true}
	for name, env := range map[string]doctor.Env{"devices-for-runs.golden": runs, "devices-for-an-ai-tool-only.golden": bare()} {
		got, path := devicesScreen(t, env), filepath.Join("testdata", name)
		if *updateScreens {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: the screen changed.\n got:\n%s\nwant:\n%s", name, got, want)
		}
	}
	if with, without := devicesScreen(t, runs), devicesScreen(t, bare()); strings.Replace(with, "\n"+installNote, "", 1) != without {
		t.Errorf("the two screens differ by more than the two lines:\n%s\n%s", with, without)
	}
}

// A LIVE VIEW IS OF A RUN, so only a computer for runs reads of one. Nothing is asked about the computer when there is no phone to say it of.
func TestDevicesSpeaksOfALiveViewOnlyOnAComputerForRuns(t *testing.T) {
	aHomeOfItsOwn(t)
	runs := bare()
	runs.Platforms = platforms.Decision{By: platforms.Told, Android: true}
	view := func(inventory.Platform, string) liveview.Availability {
		return liveview.Availability{Available: true, Port: 35118, Reason: "planted"}
	}
	for name, c := range map[string]struct {
		env   doctor.Env
		shown bool
	}{"for runs": {runs, true}, "for an AI tool": {bare(), false}} {
		var out strings.Builder
		if err := render.StyledFor(&out, ui.Mode{}, c.env.Platforms, standIn(t), liveViewForItsReaders(t.Context(), c.env, standIn(t), view)); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "live view") != c.shown {
			t.Errorf("%s: shown %v, want %v:\n%s", name, !c.shown, c.shown, out.String())
		}
	}
	asked := bare()
	asked.LookPath = func(string) (string, error) { t.Error("the computer was asked"); return "", exec.ErrNotFound }
	liveViewForItsReaders(t.Context(), asked, []inventory.Outcome{inventory.Answered(inventory.Android, nil, nil)}, view)
}

// An AI tool that may install makes its person a reader of it: by its last session, whichever tool it was.
func TestAnAIToolThatMayInstallShowsTheNote(t *testing.T) {
	session := func(changes bool, at time.Time) func(*testing.T) {
		return func(t *testing.T) {
			log := &sessionlog.Log{Folder: sessionlog.Folder(stateFolder()), Now: func() time.Time { return at },
				Session: func() sessionlog.Session { return sessionlog.Session{AppChanges: changes} }}
			if err := log.Add(sessionlog.Entry{Tool: "elements"}); err != nil {
				t.Fatal(err)
			}
			if err := log.Close(); err != nil { // Windows deletes no file that is open
				t.Fatal(err)
			}
		}
	}
	now := time.Now()
	for name, c := range map[string]struct {
		was   []func(*testing.T)
		shown bool
	}{
		"nothing is known":           {nil, false},
		"a session that may install": {[]func(*testing.T){session(true, now)}, true},
		"a session that may not":     {[]func(*testing.T){session(false, now)}, false},
		"it may not any more":        {[]func(*testing.T){session(true, now.Add(-time.Hour)), session(false, now)}, false},
	} {
		t.Run(name, func(t *testing.T) {
			aHomeOfItsOwn(t)
			for _, do := range c.was {
				do(t)
			}
			if said := devicesScreen(t, bare()); strings.Contains(said, installNote) != c.shown {
				t.Errorf("shown: %v, want %v:\n%s", !c.shown, c.shown, said)
			}
		})
	}
}

// NO MAKER AND NO SETTING'S KEY is named where installs are spoken of: the step is the same on every phone.
func TestWhatIsSaidOfInstallsNamesNoMaker(t *testing.T) {
	aHomeOfItsOwn(t)
	runs := bare()
	runs.Platforms = platforms.Decision{By: platforms.Told, Android: true}
	said := map[string]string{"devices": devicesScreen(t, runs)}
	var machine, why strings.Builder
	if err := render.JSON(&machine, standIn(t), nil); err != nil {
		t.Fatal(err)
	}
	if err := doctor.Human(&why, doctor.Diagnose(t.Context(), runs, standIn(t)), doctor.Options{Why: true}); err != nil {
		t.Fatal(err)
	}
	said["devices --json"], said["doctor --why"] = machine.String(), why.String()
	set, do := android.InstallCaveat([]android.InstallConfirmation{{VerifierValue: "1"}})
	said["a phone whose setting is read"] = set + do
	for where, text := range said {
		text = strings.Join(strings.Fields(text), " ") // a report is folded
		if !strings.Contains(text, "may wait for a tap") {
			t.Errorf("instrument guard: %s says nothing of installs:\n%s", where, text)
		}
		for _, name := range []string{"samsung", "xiaomi", "huawei", "oppo", "vivo", "oneplus", "auto blocker", "install via usb", "verify apps", "verifier_", "package_verifier"} {
			if strings.Contains(strings.ToLower(text), name) {
				t.Errorf("%s names %q:\n%s", where, name, text)
			}
		}
	}
}
