package doctor

import (
	"context"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// AITools is whether the person's own AI tool can drive a phone here through `nth-agent mcp`, in one line. It needs adb and an Android
// phone or emulator, and nothing else: no Appium, no account, no workspace.
type AITools struct {
	Ready bool   `json:"ready"`
	Says  string `json:"says"`
	// Command is the one thing to type next, and Then what comes after it: on a computer that leads with this line (RunsUnasked), and
	// cannot do it yet for want of something a command installs.
	Command string `json:"command,omitempty"`
	Then    string `json:"then,omitempty"`
}

// onceUnlocked ends the line about a phone locked behind its code, which is its own next step.
const onceUnlocked = "once it is unlocked."

// AIToolsHere reads it from the same look at this computer's phones the rest of the report is made from.
func AIToolsHere(outcomes []inventory.Outcome) *AITools {
	for _, o := range outcomes {
		if o.Platform() != inventory.Android {
			continue
		}
		withheld := false
		for _, n := range o.Notes() {
			withheld = withheld || n.Withheld()
		}
		switch {
		case o.IsNotAsked():
			return &AITools{Says: "not checked: they drive Android phones, and this computer is not set for those."}
		case o.IsCouldNotAsk():
			return &AITools{Says: "cannot drive a phone here yet: " + strings.TrimSuffix(o.Reason(), ".") + "."}
		case len(o.Offerable()) > 0:
			return &AITools{Ready: true, Says: "can drive the Android phone here. To connect yours: " + command.Line("mcp setup")}
		case withheld:
			return &AITools{Says: "can drive the Android phone here " + onceUnlocked}
		}
		return &AITools{Says: "can drive an Android phone here once one is connected and ready, or an emulator runs."}
	}
	return nil
}

// notYet is AIToolsHere's answer on a computer that is for nothing but an AI tool as far as anybody said, and whose AI tool cannot use
// a phone yet: the one next step, in the words the AI tool itself is given (internal/android/install.go).
func notYet(w android.Where, outcomes []inventory.Outcome) *AITools {
	const cannot = "cannot use a phone here yet. "
	for _, o := range outcomes {
		if o.Platform() != inventory.Android {
			continue
		}
		switch {
		case android.IsNotInstalled(o):
			step := android.InstallAdb(w)
			if step.Command == "" {
				return &AITools{Says: cannot + android.NoAdb + " " + step.Says + " " + android.AfterInstall}
			}
			return &AITools{Says: cannot + android.NoAdb + " " + step.Says, Command: step.Command, Then: android.AfterInstall}
		case o.IsCouldNotAsk():
			return &AITools{Says: cannot + strings.ToUpper(o.Reason()[:1]) + strings.TrimSuffix(o.Reason()[1:], ".") + ".", Then: o.Remedy()}
		case len(o.Unusable()) > 0:
			return &AITools{Says: cannot + android.StateStep(o.Unusable()[0].State)}
		case len(o.LeftOut()) > 0:
			return &AITools{Says: cannot + "The phone " + o.LeftOut()[0].ID + " is " + o.LeftOut()[0].How + ". Plug it in with a USB cable, then ask again."}
		}
		return &AITools{Says: cannot + android.NoPhone}
	}
	return nil
}

// saidForRuns says whether somebody, or the farm, showed that this computer is for NthCase's runs: its phones were chosen or named, it
// connected before, or an Appium was named.
func (env Env) saidForRuns() bool {
	return env.Connected || env.AppiumURL != "" || env.Platforms.Decided() && env.Platforms.By != platforms.System
}

// ForRuns is ForAITools' rule for a command that makes no report (`devices`): somebody said so, or an Appium is installed or answers here.
// It asks no more than it needs to.
func ForRuns(ctx context.Context, env Env) bool {
	if env.saidForRuns() {
		return true
	}
	if _, installed := appiumOnPath(env); installed {
		return true
	}
	return appiumEndpoint(ctx, env).State == Satisfied
}

// ForAITools adds that line to the report, and settles what the rest is about.
//
// A COMPUTER WITH adb, A PHONE AND NO APPIUM IS WHOLE FOR AN AI TOOL, and doctor used to open with "Android: not ready — 4 steps
// to go" on it: what `mcp setup` sends a person here to read was a list of things their AI tool does not need. So when the AI tool
// can work and nobody showed that this computer is for NthCase's runs, the AI tool leads and the steps are said to be a run's.
//
// AND SO IS ONE WHERE IT CANNOT WORK YET (THE_FIRST_MINUTE_ON_A_BARE_COMPUTER): a person with nothing installed was sent here by their
// AI tool, and read that nobody had said whether this computer is for Android phones. The line leads there too, and carries its step.
//
// ANYTHING THAT SHOWS IT IS FOR RUNS KEEPS EVERY WORD AS IT WAS: somebody chose its phones, the farm named them, it connected
// before, an Appium is here or was named. Nothing is left out either way, and the exit code is the same.
func (r *Report) ForAITools(env Env, outcomes []inventory.Outcome) {
	r.AITools = AIToolsHere(outcomes)
	if r.AITools == nil || env.saidForRuns() {
		return
	}
	noAppium := false
	for _, c := range r.Checks {
		switch c.Name {
		case "Appium":
			noAppium = c.State == Missing // asked for or not: with no phone attached it stops nothing, and is still not here
		case appiumEndpointName:
			if c.State == Satisfied {
				return
			}
		}
	}
	if !noAppium {
		return
	}
	r.RunsUnasked = true
	if !r.AITools.Ready {
		where := env.computer()
		withheld := strings.HasSuffix(r.AITools.Says, onceUnlocked)
		if !withheld {
			r.AITools = notYet(where, outcomes)
		}
		for i, c := range r.Checks { // doctor --why says the same step
			if c.Name == "adb" && c.State == Missing {
				r.Checks[i].Remedy = android.InstallAdb(where).Sentence()
			}
		}
	}
	if len(r.Steps) == 0 {
		return // nothing here is asked for yet, and each platform's line says that
	}
	for i, line := range r.Platforms {
		if line.Platform == inventory.Android {
			r.Platforms[i].Says = things(len(r.Steps), "step") + " to go for NthCase test runs, which need Appium. Your AI tool does not."
		}
	}
}

// writeAITools says the line; leads, when it opens the report.
func writeAITools(say func(...string), m ui.Mode, a *AITools, leads bool, width int) {
	if a == nil {
		return
	}
	if a.Ready {
		say(m.Marked(ui.MarkOK, "AI tools: "+a.Says, m.Good, width)...)
		return
	}
	if !leads {
		say(m.Marked(ui.MarkNote, "AI tools: "+a.Says, m.Dim, width)...)
		return
	}
	say(m.Marked(ui.MarkLook, "AI tools: "+a.Says, nil, width)...)
	pad := strings.Repeat(" ", m.GutterWidth())
	if a.Command != "" {
		say(m.DoLine(pad, a.Command, 0)...) // never folded: one broken over two lines is copied in halves
	}
	if a.Then != "" {
		say(m.Indented(pad, a.Then, nil, width)...)
	}
}
