package android_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// THE_FIRST_MINUTE_ON_A_BARE_COMPUTER: whoever finds adb missing says how to install it, with a step this computer can take.

const (
	adaLocal  = `C:\Users\ada\AppData\Local`
	toolsPage = "https://developer.android.com/tools/releases/platform-tools"
)

func TestTheInstallStepIsOneThisComputerCanTake(t *testing.T) {
	local := map[string]string{"LOCALAPPDATA": adaLocal}
	alias := adaLocal + `\Microsoft\WindowsApps\winget.exe`
	for name, c := range map[string]struct {
		w             android.Where
		command, says string
	}{
		"a Mac with Homebrew on PATH":          {where("darwin", nil, map[string]string{"brew": "/opt/homebrew/bin/brew"}), "brew install --cask android-platform-tools", ""},
		"Homebrew on Apple silicon, off PATH":  {where("darwin", nil, nil, "/opt/homebrew/bin/brew"), "brew install --cask android-platform-tools", ""},
		"Homebrew on Intel, off PATH":          {where("darwin", nil, nil, "/usr/local/bin/brew"), "brew install --cask android-platform-tools", ""},
		"a Mac without Homebrew":               {where("darwin", nil, nil), "", "SDK Platform-Tools for Mac from " + toolsPage},
		"Windows with winget on PATH":          {where("windows", local, map[string]string{"winget.exe": alias}), "winget install Google.PlatformTools", ""},
		"Windows with winget off PATH":         {where("windows", local, map[string]string{alias: alias}), "winget install Google.PlatformTools", ""},
		"Windows without winget":               {where("windows", local, nil), "", "SDK Platform-Tools for Windows from " + toolsPage},
		"Linux":                                {where("linux", nil, nil), "", "SDK Platform-Tools for Linux from " + toolsPage},
		"Linux, whatever package manager runs": {where("linux", nil, map[string]string{"apt-get": "/usr/bin/apt-get", "dnf": "/usr/bin/dnf", "brew": "/opt/brew/bin/brew"}), "", "SDK Platform-Tools for Linux from " + toolsPage},
	} {
		step := android.InstallAdb(c.w)
		if step.Command != c.command || !strings.Contains(step.Says, c.says) {
			t.Errorf("%s: %+v", name, step)
		}
		whole := android.NoAdbHere(c.w)
		for _, want := range []string{android.NoAdb, step.Says, step.Command, "plug in the phone", "turn on USB debugging", "ask again."} {
			if !strings.Contains(whole, want) {
				t.Errorf("%s: it does not say %q: %s", name, want, whole)
			}
		}
		if strings.Contains(whole, "Android Studio") {
			t.Errorf("%s: Android Studio is a lot to install for adb: %s", name, whole)
		}
		if c.command == "" && !strings.Contains(whole, "move the platform-tools folder in it to your home folder") {
			t.Errorf("%s: it does not say where the download goes: %s", name, whole)
		}
	}
}

// EVERY ROUTE THE AGENT NAMES ENDS WHERE IT LOOKS, with a PATH that holds no adb: the AI tool was started before, or from the Dock.
func TestAdbIsFoundWithoutPathAfterEveryRouteTheAgentNames(t *testing.T) {
	local := map[string]string{"LOCALAPPDATA": adaLocal}
	winget := adaLocal + `\Microsoft\WinGet\Packages\Google.PlatformTools_Microsoft.Winget.Source_8wekyb3d8bbwe\platform-tools\adb.exe`
	for name, c := range map[string]struct {
		system string
		env    map[string]string
		adb    string
		from   string
	}{
		"Homebrew, Apple silicon": {"darwin", nil, "/opt/homebrew/bin/adb", "in Homebrew's folder"},
		"Homebrew, Intel":         {"darwin", nil, "/usr/local/bin/adb", "in Homebrew's folder"},
		"winget":                  {"windows", local, winget, "in winget's folder"},
		"the download, Mac":       {"darwin", nil, "/home/ada/platform-tools/adb", "in the platform-tools folder of your home folder"},
		"the download, Linux":     {"linux", nil, "/home/ada/platform-tools/adb", "in the platform-tools folder of your home folder"},
		"the download, Windows":   {"windows", local, `C:\Users\ada\platform-tools\adb.exe`, "in the platform-tools folder of your home folder"},
	} {
		w := where(c.system, c.env, nil, c.adb)
		if c.system == "windows" {
			w.Home = `C:\Users\ada`
		}
		if got, found := android.FindAdb(w); !found || got != (android.Found{Path: c.adb, From: c.from}) {
			t.Errorf("%s: %+v, found %v", name, got, found)
		}
		w.IsFile = func(string) bool { return false }
		if android.HasAdb(w) {
			t.Errorf("%s: adb is found where there is none", name)
		}
	}
	both := where("darwin", nil, nil, "/home/ada/Library/Android/sdk/platform-tools/adb", "/opt/homebrew/bin/adb")
	if got, _ := android.FindAdb(both); got.From != "in Android Studio's SDK folder" {
		t.Errorf("a computer that had an adb runs another one now: %+v", got)
	}
}

// `devices` says the step; the probe's own remedy, which `connect` says, is doctor's whole list; any other outcome is left alone.
func TestOnlyTheAnswerThatNeedsAdbAloneCarriesItsStep(t *testing.T) {
	missing := android.Probe{Enabled: true, Run: func(context.Context, ...string) (string, error) {
		return "", &exec.Error{Name: "adb", Err: exec.ErrNotFound}
	}}.Outcome(context.Background())
	if !android.IsNotInstalled(missing) || !strings.Contains(missing.Remedy(), "doctor") {
		t.Fatalf("%q %q", missing.Reason(), missing.Remedy())
	}
	other := inventory.CouldNotAsk(inventory.Android, "adb could not be asked", "restart it")
	apple := inventory.CouldNotAsk(inventory.IOS, android.NotInstalled, "x")
	got := android.WithInstallStep(where("linux", nil, nil), []inventory.Outcome{missing, other, apple})
	if r := got[0].Remedy(); !strings.Contains(r, toolsPage) || strings.Contains(r, "doctor") || got[0].Reason() != android.NotInstalled {
		t.Errorf("%q", r)
	}
	if got[1].Remedy() != "restart it" || got[2].Remedy() != "x" {
		t.Errorf("another outcome was changed: %q, %q", got[1].Remedy(), got[2].Remedy())
	}
}

// EACH STATE HAS ONE STEP OF ITS OWN, in words that mean something when an AI tool repeats them.
func TestEachStateOfAPhoneSaysItsOneStep(t *testing.T) {
	for state, want := range map[string]string{
		"unauthorized":   "tap Allow on its “Allow USB debugging?” message",
		"offline":        "Unplug the cable, plug it back in",
		"authorizing":    "ask again in a moment",
		"connecting":     "ask again in a moment",
		"no permissions": "steps for Linux at https://developer.android.com/studio/run/device",
		"recovery":       "Restart it as usual",
		"sideload":       "Restart it as usual",
		"bootloader":     "Restart it as usual",
		"sleepwalking":   "adb says the phone is “sleepwalking”",
	} {
		if says := android.StateStep(state); !strings.Contains(says, want) {
			t.Errorf("%s: %q does not say %q", state, says, want)
		}
	}
	for _, says := range []string{android.NoPhone, android.AfterInstall, android.StateStep("unauthorized"), android.StateStep("offline"), android.StateStep("authorizing"),
		android.StateStep("no permissions"), android.StateStep("recovery"), android.StateStep("sleepwalking")} {
		if !strings.Contains(strings.ToLower(says), "ask again") {
			t.Errorf("it does not say to ask again: %q", says)
		}
		for _, ours := range []string{"doctor", "re-run", "npx", "kill-server", "--"} {
			if strings.Contains(says, ours) {
				t.Errorf("%q means nothing to the person an AI tool repeats it to: %q", ours, says)
			}
		}
	}
	for _, both := range []string{"plug one in with a USB cable", "turn on USB debugging", "search the phone's Settings for “Build number” and tap it seven times"} {
		if !strings.Contains(android.NoPhone, both) {
			t.Errorf("no phone and USB debugging off look the same to adb, so both are named: %q", android.NoPhone)
		}
	}
}
