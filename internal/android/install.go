package android

import (
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// ── HOW TO GET adb, SAID WHEREVER IT IS FOUND MISSING (THE_FIRST_MINUTE_ON_A_BARE_COMPUTER) ──────────────────────────
//
// The answer to an AI tool, `devices`, doctor and `mcp setup` each said "see doctor", and doctor named the step only behind --why. A
// person with nothing installed went round in a circle. Now each says the step itself, and all of them take it from here.
//
// THE STEP IS ONE THIS COMPUTER CAN TAKE: a package manager's command only when that package manager is here, and Google's own
// download otherwise. Each name was read at its source on 2026-12-19:
//   - Homebrew: formulae.brew.sh/api/cask/android-platform-tools.json, which links adb into $HOMEBREW_PREFIX/bin;
//   - winget: microsoft/winget-pkgs, manifests/g/Google/PlatformTools, a zip whose folder goes on PATH, with no link in winget's
//     own Links folder (ArchiveBinariesDependOnPath);
//   - the download: developer.android.com/tools/releases/platform-tools, whose zip for every system holds one folder, platform-tools.
//
// Linux gets the download alone: which package of a distribution holds a working adb differs from one to the next, and that one is
// apt's or dnf's says nothing of it.
//
// EVERY ROUTE NAMED HERE ENDS IN A FOLDER FindAdb LOOKS IN (routeFolders), so adb is found by a program that was started before it was
// installed, or with a PATH shorter than a terminal's.

// NotInstalled is the probe's reason when no adb is on this computer.
const NotInstalled = "the Android tools are not installed on this computer (adb was not found)"

// NoAdb is the same for a person who never heard of adb.
const NoAdb = "adb, the program that talks to Android phones, is not on this computer."

// AfterInstall is what comes once adb is there.
const AfterInstall = "Then plug in the phone, turn on USB debugging on it, and ask again."

// InstallStep is how adb is put on one computer.
type InstallStep struct {
	Says    string // what to do; with a Command, the words before it
	Command string // typed whole in a terminal, or "" when there is none
}

// InstallAdb is the step for the computer w describes.
func InstallAdb(w Where) InstallStep {
	switch {
	case w.System == "darwin" && hasBrew(w):
		return InstallStep{"To install it, run this in a terminal:", "brew install --cask android-platform-tools"}
	case w.System == "windows" && hasWinget(w):
		return InstallStep{"To install it, run this in a terminal:", "winget install Google.PlatformTools"}
	}
	system := map[string]string{"darwin": " for Mac", "windows": " for Windows", "linux": " for Linux"}[w.System]
	return InstallStep{Says: "To install it, download SDK Platform-Tools" + system + " from https://developer.android.com/tools/releases/platform-tools, " +
		"open the zip file, and move the platform-tools folder in it to your home folder" + homeOn(w) + "."}
}

// homeOn names the home folder where a person may not know it by that word.
func homeOn(w Where) string {
	if w.System == "windows" && w.Home != "" {
		return " (" + w.Home + ")"
	}
	return ""
}

// Sentence is the step in running text.
func (s InstallStep) Sentence() string {
	if s.Command == "" {
		return s.Says
	}
	return s.Says + " `" + s.Command + "`."
}

// NoAdbHere is the whole answer on the computer w describes: what is missing, the step, and what comes after it.
func NoAdbHere(w Where) string {
	return strings.Join([]string{NoAdb, InstallAdb(w).Sentence(), AfterInstall}, " ")
}

// HasAdb says whether adb is on the computer w describes.
func HasAdb(w Where) bool { _, found := FindAdb(w); return found }

// IsNotInstalled says whether o is a probe that found no adb.
func IsNotInstalled(o inventory.Outcome) bool {
	return o.Platform() == inventory.Android && o.IsCouldNotAsk() && o.Reason() == NotInstalled
}

// WithInstallStep is outcomes with the install step as the remedy of one that found no adb: for `devices`, which needs adb alone.
// `connect` keeps the probe's own remedy, because a run needs more than adb, and doctor lists all of it in order.
func WithInstallStep(w Where, outcomes []inventory.Outcome) []inventory.Outcome {
	out := make([]inventory.Outcome, len(outcomes))
	for i, o := range outcomes {
		if IsNotInstalled(o) {
			o = inventory.CouldNotAsk(inventory.Android, NotInstalled, InstallAdb(w).Sentence()+" "+AfterInstall)
		}
		out[i] = o
	}
	return out
}

// brewFolders are where Homebrew links programs: on Apple silicon, then on Intel.
var brewFolders = []string{"/opt/homebrew/bin", "/usr/local/bin"}

func hasBrew(w Where) bool {
	if _, err := w.LookPath("brew"); err == nil {
		return true
	}
	for _, folder := range brewFolders {
		if w.IsFile(w.Join(folder, "brew")) {
			return true
		}
	}
	return false
}

// hasWinget looks past PATH too. winget.exe is an alias Windows keeps, which is no regular file, so LookPath is asked and not IsFile.
func hasWinget(w Where) bool {
	if _, err := w.LookPath("winget.exe"); err == nil {
		return true
	}
	local := w.Getenv("LOCALAPPDATA")
	if local == "" {
		return false
	}
	_, err := w.LookPath(w.Join(local, "Microsoft", "WindowsApps", "winget.exe"))
	return err == nil
}

// routeFolders is the folder adb itself is in after each install route InstallAdb names on this system.
func routeFolders(w Where) []Found {
	var folders []Found
	switch w.System {
	case "darwin":
		for _, folder := range brewFolders {
			folders = append(folders, Found{Path: folder, From: "in Homebrew's folder"})
		}
	case "windows":
		if local := w.Getenv("LOCALAPPDATA"); local != "" {
			// <package>_<source>, as winget names the folder of a package a person installs for themself (PortableFlow.cpp,
			// GetPortableProductCode), then the folder in Google's zip.
			folders = append(folders, Found{Path: w.Join(local, "Microsoft", "WinGet", "Packages",
				"Google.PlatformTools_Microsoft.Winget.Source_8wekyb3d8bbwe", "platform-tools"), From: "in winget's folder"})
		}
	}
	if w.Home != "" {
		folders = append(folders, Found{Path: w.Join(w.Home, "platform-tools"), From: "in the platform-tools folder of your home folder"})
	}
	return folders
}

// ── A PHONE THAT CANNOT BE USED YET, AND THE ONE STEP THAT CHANGES IT ────────────────────────────────────────────────
//
// In words an AI tool can repeat to the person as they are. `devices`, doctor's steps and `connect` keep their own (remedyFor), which
// speak to somebody who runs commands.

// NoPhone is said when adb lists nothing. A phone with USB debugging off is not listed at all, so both are named.
const NoPhone = "No Android phone was found. If none is plugged in, plug one in with a USB cable. If one is, turn on USB debugging on it: " +
	"search the phone's Settings for “Build number” and tap it seven times, then turn on USB debugging in Developer options. Then ask again."

// StateStep is what to do about a phone adb lists in a state it cannot be used in.
func StateStep(state string) string {
	for _, known := range []struct{ state, step string }{
		{"unauthorized", "Unlock the phone and tap Allow on its “Allow USB debugging?” message, then ask again. If there is no message, unplug the cable and plug it back in."},
		{"offline", "The phone is plugged in but does not answer. Unplug the cable, plug it back in, then ask again. If that does not help, restart the phone."},
		{"authorizing", "The phone is still connecting. Keep it plugged in and unlocked, and ask again in a moment."},
		{"connecting", "The phone is still connecting. Keep it plugged in and unlocked, and ask again in a moment."},
		{"no permissions", "This computer does not let your account use the phone. Follow the steps for Linux at https://developer.android.com/studio/run/device, plug the phone in again, then ask again."},
		{"recovery", serviceMode}, {"sideload", serviceMode}, {"rescue", serviceMode}, {"bootloader", serviceMode},
	} {
		if strings.HasPrefix(state, known.state) {
			return known.step
		}
	}
	return "adb says the phone is “" + state + "”. Unplug the cable, plug it back in, then ask again. If that does not help, restart the phone."
}

const serviceMode = "The phone is in a service mode. Restart it as usual, then ask again."
