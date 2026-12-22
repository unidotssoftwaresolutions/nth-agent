package doctor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// THE_FIRST_MINUTE_ON_A_BARE_COMPUTER: a person's AI tool sent them to doctor, and nothing here is for NthCase's runs.

func bare() map[string]computer {
	unauthorized := []inventory.Unusable{inventory.NewUnusable("R5CT10ABCDE", "unauthorized", "Unlock the phone and tap Allow on the 'Allow USB debugging?' dialog, then re-run.")}
	return map[string]computer{
		"mac-bare":              {system: "darwin", has: "brew", appium: refused},
		"linux-bare":            {system: "linux", appium: refused},
		"linux-bare-terminal":   {system: "linux", set: platforms.Decision{By: platforms.System, Android: true}, appium: refused},
		"windows-bare":          {system: "windows", has: "winget.exe", appium: refused},
		"linux-bare-adb":        {system: "linux", has: "adb", appium: refused},
		"mac-bare-unauthorized": {system: "darwin", has: "brew adb", stuck: unauthorized, appium: refused},
	}
}

func asked(t *testing.T, m computer, env Env, why bool) (Report, string) {
	t.Helper()
	r := Diagnose(context.Background(), env, m.outcomes())
	r.ForAITools(env, m.outcomes())
	return r, render(t, r, Options{Why: why})
}

// noXcode is a Mac without one.
type noXcode struct{ Simulators }

func (noXcode) HasXcode(context.Context) bool                       { return false }
func (noXcode) Open(context.Context) ([]simhelper.Simulator, error) { return nil, simhelper.ErrNoXcode }

// AMENDED (0.10.1): the screens are asked about iOS too, as doctor does. The two of a Mac gained one line; Linux's and Windows' are as they were.
func TestGoldenABareComputerOpensWithTheOneNextStep(t *testing.T) {
	for name, m := range bare() {
		t.Run(name, func(t *testing.T) {
			r, _ := asked(t, m, m.env(), false)
			r.ForSimulators(t.Context(), m.system, m.env().Platforms, noXcode{})
			out := render(t, r, Options{})
			golden(t, "short-"+name+".golden", out)
			_, why := asked(t, m, m.env(), true)
			step := android.InstallAdb(m.env().computer())
			for _, text := range []string{out, why} {
				if !strings.HasPrefix(text, "! AI tools: cannot use a phone here yet. ") || strings.Contains(text, "nothing here stops a run") {
					t.Errorf("it does not open with the AI tools' step:\n%s", text)
				}
				first, _, _ := strings.Cut(text, "\n\n")
				if _, err := m.look("adb"); err != nil && !strings.Contains(unwrapped(first), step.Says) || !strings.Contains(first, step.Command) && err != nil {
					t.Errorf("the install step is not in its first lines:\n%s", text)
				}
			}
			if before := m.report(); !r.RunsUnasked || len(r.Steps) != len(before.Steps) || ExitCode(r) != ExitCode(before) {
				t.Errorf("what a run needs, or the exit code, has changed: %+v", r)
			}
			for _, c := range r.Checks {
				if c.Name == "adb" && c.State == Missing && c.Remedy != step.Sentence() {
					t.Errorf("doctor --why says another step: %q", c.Remedy)
				}
			}
			if b, _ := json.Marshal(r); step.Command != "" && m.has != "brew adb" && !strings.Contains(string(b), `"command":"`+step.Command+`"`) {
				t.Errorf("--json does not carry the command: %s", b)
			}
		})
	}
}

// ANYTHING THAT SHOWS THE COMPUTER IS FOR RUNS KEEPS EVERY WORD, whatever is missing on it, in both views.
func TestAComputerForRunsReadsAsItDid(t *testing.T) {
	for name, m := range bare() {
		for sign, change := range map[string]func(*computer, *Env){
			"its owner chose":     func(m *computer, e *Env) { e.Platforms = told(true, false) },
			"--skip was typed":    func(m *computer, e *Env) { e.Platforms = platforms.Decision{By: platforms.Skipped, Android: true} },
			"the farm said":       func(m *computer, e *Env) { e.Platforms = platforms.Decision{By: platforms.Farm, Android: true} },
			"it connected before": func(m *computer, e *Env) { e.Connected = true },
			"an Appium was named": func(m *computer, e *Env) { e.AppiumURL = "http://127.0.0.1:4725" },
			"an Appium answers":   func(m *computer, e *Env) { e.AppiumStatus = func(context.Context, string) error { return nil } },
			"Appium is installed": func(m *computer, e *Env) { m.has += " node npm appium"; e.LookPath = m.look },
		} {
			m, env := m, m.env()
			change(&m, &env)
			was := Diagnose(context.Background(), env, m.outcomes())
			was.AITools = AIToolsHere(m.outcomes())
			for _, why := range []bool{false, true} {
				if r, out := asked(t, m, env, why); r.RunsUnasked || out != render(t, was, Options{Why: why}) {
					t.Errorf("%s, %s, why=%v: its screen changed:\n%s", name, sign, why, out)
				}
			}
		}
	}
}
