package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/render"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// WHAT `devices` AND `doctor` SAID IN 0.8.1, WORD FOR WORD, on a bare computer, on one set up for an AI tool alone, and on one for runs, each a
// Mac, a Linux and a Windows computer. The files under testdata/as-0.8.1 were written by 0.8.1 itself: this file was put in its tree and run there
// with -update-0.8.1. Do not write them from a later tree. What the AI tool is told is held the same way in internal/drive.
var update081 = flag.Bool("update-0.8.1", false, "write what this tree says as what 0.8.1 said; only for 0.8.1's own tree")

func as081(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "as-0.8.1", name)
	if *update081 {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	record, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := withBothIDs(t, name, string(record)); got != want {
		t.Errorf("%s is not what 0.8.1 said:\n%s\n0.8.1 said\n%s", name, got, want)
	}
}

// AMENDED (0.10.1): ONE COMMAND IN doctor --why HAS ITS TWO IDS. WAS: the bare setup-ios, which built WebDriverAgent in 0.8.1 and has put an AI tool's
// helper app on the iPhone since 0.10.0, so the sentence was not true any more, on any system. The files stay as 0.8.1 wrote them, and this is the one
// rule they are read by: that sentence, once for each of the 18 computers. NOTHING ELSE IS READ OTHERWISE, on a Mac, on Linux or on Windows.
func withBothIDs(t *testing.T, name, record string) string {
	t.Helper()
	if name != "doctor-why.txt" {
		return record
	}
	const was = `  DEVELOPMENT_TEAM on the command line — which 'npx nthcase-agent@latest
  setup-ios' does, and which covers every target — overrides all of it
`
	const is = `  DEVELOPMENT_TEAM on the command line — which 'npx nthcase-agent@latest
  setup-ios --ios-team-id TEAM --ios-wda-bundle-id
  com.yourcompany.WebDriverAgentRunner' does, and which covers every target —
  overrides all of it
`
	if n := strings.Count(record, was); n != 18 {
		t.Fatalf("instrument guard: 0.8.1's sentence is in its record %d times", n)
	}
	return strings.ReplaceAll(record, was, is)
}

// computer081 is a made-up computer: nothing of this one is asked.
type computer081 struct {
	title, system string
	programs      []string
	phone, runs   bool
}

func (c computer081) look(name string) (string, error) {
	if slices.Contains(c.programs, name) {
		return "/usr/bin/" + name, nil
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func (c computer081) env() doctor.Env {
	home := map[string]string{"windows": `C:\Users\ada`, "darwin": "/Users/ada", "linux": "/home/ada"}[c.system]
	sdk := android.Where{System: c.system, Home: home, LookPath: c.look, Getenv: func(string) string { return "" }, IsFile: func(string) bool { return false }}
	refused := errors.New("dial tcp 127.0.0.1:4723: connect: connection refused")
	env := doctor.Env{System: c.system, LookPath: c.look, SDK: &sdk,
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			switch {
			case name == "appium" && len(args) > 0 && args[0] == "driver":
				return "- uiautomator2@7.5.2 [installed (npm)]", nil
			case name == "xcodebuild":
				return "", errors.New("xcode-select: error: tool 'xcodebuild' requires Xcode")
			}
			return "", nil
		},
		DialTimeout:      func(string, string, time.Duration) (net.Conn, error) { return nil, refused },
		AdbServerOwner:   func(net.Conn) (int, bool) { return 0, false },
		AppiumStatus:     func(context.Context, string) error { return refused },
		IosIdentities:    func(context.Context) ([]ios.Identity, error) { return nil, nil },
		IosDeveloperMode: func(context.Context) ([]doctor.DeveloperModeReading, error) { return nil, nil },
	}
	if c.system != "darwin" {
		env.Platforms = platforms.Decision{By: platforms.System, Android: true}
	}
	if c.runs {
		env.Platforms = platforms.Decision{By: platforms.Told, Android: true}
	}
	return env
}

// outcomes is what the real probe says there.
func (c computer081) outcomes(t *testing.T) []inventory.Outcome {
	t.Helper()
	p := fakephone.New()
	p.Gone = !c.phone
	droid := android.Probe{Enabled: true, Run: func(ctx context.Context, args ...string) (string, error) {
		if _, err := c.look("adb"); err != nil {
			return "", err
		}
		out, err := p.Answer(ctx, args, "")
		return string(out), err
	}}.Outcome(t.Context())
	apple := inventory.NotHere(inventory.IOS, ios.NeedsAMac)
	switch {
	case c.runs:
		apple = inventory.NotAsked(inventory.IOS)
	case c.system == "darwin":
		apple = inventory.Answered(inventory.IOS, nil, nil)
	}
	return []inventory.Outcome{droid, apple}
}

func TestDevicesAndDoctorSayWhat081Said(t *testing.T) {
	aHomeOfItsOwn(t)
	var computers []computer081
	for _, system := range []string{"darwin", "linux", "windows"} {
		installs := map[string]string{"darwin": "brew", "linux": "apt-get", "windows": "winget.exe"}[system]
		computers = append(computers,
			computer081{title: "bare", system: system},
			computer081{title: "bare, with a program that installs others", system: system, programs: []string{installs}},
			computer081{title: "for an AI tool only", system: system, programs: []string{installs, "adb"}, phone: true},
			computer081{title: "for an AI tool only, no phone plugged in", system: system, programs: []string{installs, "adb"}},
			computer081{title: "for runs", system: system, programs: []string{installs, "adb", "node", "npm", "appium"}, phone: true, runs: true},
			computer081{title: "for runs, nothing on it yet", system: system, runs: true},
		)
	}
	var devices, short, why strings.Builder
	for _, c := range computers {
		title := fmt.Sprintf("════ %s: %s\n", c.system, c.title)
		env, outcomes := c.env(), c.outcomes(t)

		listed := withInstallNoteForItsReaders(t.Context(), env, android.WithInstallStep(*env.SDK, outcomes))
		devices.WriteString(title)
		if err := render.StyledFor(&devices, ui.Mode{}, env.Platforms, listed, nil); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&devices, "exit %d\n\n", render.ExitCode(listed))

		report := doctor.Diagnose(t.Context(), env, outcomes)
		report.ForAITools(env, outcomes)
		for _, screen := range []struct {
			to  *strings.Builder
			why bool
		}{{&short, false}, {&why, true}} {
			screen.to.WriteString(title)
			if err := doctor.Human(screen.to, report, doctor.Options{Why: screen.why}); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(screen.to, "exit %d\n\n", doctor.ExitCode(report))
		}
	}
	as081(t, "devices.txt", devices.String())
	as081(t, "doctor.txt", short.String())
	as081(t, "doctor-why.txt", why.String())
}
