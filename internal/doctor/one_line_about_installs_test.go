package doctor

import (
	"context"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// withNote is a computer's phones with what the probe says about installing on them.
func (m computer) withNote(setting string) []inventory.Outcome {
	reason, remedy := android.InstallCaveat([]android.InstallConfirmation{{Serial: m.phones[0].ID, VerifierValue: setting, Asked: true}})
	return []inventory.Outcome{inventory.AnsweredWithCaveat(inventory.Android, m.phones, nil, reason, remedy), inventory.NotAsked(inventory.IOS)}
}

// THE LONG VERSION IS doctor --why's, whole, and the short screen has none of it. It stops nothing and changes no exit code.
func TestWhySaysInFullThatAnInstallMayWaitForATap(t *testing.T) {
	m := ready
	m.phones = []inventory.Offerable{{ID: "R5CT10ABCDE", Model: "Pixel 8", FormFactor: "phone"}}
	var both strings.Builder
	for _, setting := range []string{"", "1"} {
		with, without := Diagnose(context.Background(), m.env(), m.withNote(setting)), Diagnose(context.Background(), m.env(), m.outcomes())
		said, plain := render(t, with, Options{Why: true}), render(t, without, Options{Why: true})
		at := strings.Index(said, "! Installing an app: ")
		if at < 0 {
			t.Fatalf("--why does not say it:\n%s", said)
		}
		block, _, _ := strings.Cut(said[at:], "\n\n")
		if block = strings.TrimRight(block, "\n") + "\n"; strings.Replace(said, "\n"+block, "", 1) != plain {
			t.Errorf("--why says something else too:\n%s", said)
		}
		both.WriteString(block + "\n")
		if short := render(t, with, Options{}); short != render(t, without, Options{}) {
			t.Errorf("the short screen changed:\n%s", short)
		}
		if ExitCode(with) != ExitCode(without) {
			t.Error("the exit code changed")
		}
	}
	golden(t, "why-installs.golden", both.String())
}

// ForRuns is the report's own rule, for a command that makes none: the two agree on every computer.
func TestDevicesAndDoctorAgreeOnWhatAComputerIsFor(t *testing.T) {
	phone := []inventory.Offerable{{ID: "R5CT10ABCDE", Model: "Pixel 8", FormFactor: "phone"}}
	only := computer{system: "darwin", has: "brew adb", appium: refused, phones: phone, files: []string{"/home/ada/Library/Android/sdk/platform-tools/adb"}}
	for name, c := range map[string]struct {
		change func(*computer, *Env)
		runs   bool
	}{
		"an AI tool alone":          {func(*computer, *Env) {}, false},
		"the system can do no more": {func(_ *computer, e *Env) { e.Platforms = platforms.Decision{By: platforms.System, Android: true} }, false},
		"its owner chose":           {func(_ *computer, e *Env) { e.Platforms = told(true, false) }, true},
		"the farm said":             {func(_ *computer, e *Env) { e.Platforms = platforms.Decision{By: platforms.Farm, Android: true} }, true},
		"it connected before":       {func(_ *computer, e *Env) { e.Connected = true }, true},
		"an Appium was named":       {func(_ *computer, e *Env) { e.AppiumURL = "http://127.0.0.1:4725" }, true},
		"an Appium answers":         {func(_ *computer, e *Env) { e.AppiumStatus = func(context.Context, string) error { return nil } }, true},
		"Appium is installed":       {func(m *computer, e *Env) { m.has += " appium"; e.LookPath = m.look }, true},
	} {
		m, env := only, only.env()
		c.change(&m, &env)
		r := Diagnose(context.Background(), env, m.outcomes())
		r.ForAITools(env, m.outcomes())
		if got := ForRuns(context.Background(), env); got != c.runs || r.RunsUnasked == c.runs {
			t.Errorf("%s: ForRuns says %v and doctor %v, want %v", name, got, !r.RunsUnasked, c.runs)
		}
	}
}
