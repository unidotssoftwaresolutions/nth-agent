package simhelper

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ── THE SIMULATORS OF THIS MAC ───────────────────────────────────────────────────────────────────────────────────────
//
// Apple's simctl knows them, and does all that needs no helper. Each call is pointed at the Xcode that was found, so nobody has to select one.
//
// WHY THERE IS NONE TO USE is one of the errors below, whose words are a fact and then the one next step. The AI tool is given them as they are,
// and doctor says the same step.

var (
	// ErrNoIOS is an Xcode that nobody got an iOS version for.
	ErrNoIOS = errors.New("Xcode has no iOS simulator yet. In Xcode, open Settings > Components and get an iOS version. Then ask again.")
	// ErrNoneOpen is a Mac that could open one. The agent does not: which one to use is the person's choice. XCODE 27.2 HAS NO SIMULATOR
	// APP: its simulators open in Device Hub, which it keeps inside itself. An older Xcode has the Simulator app. The step opens whichever this
	// Mac has, and says nothing of the one it has not.
	ErrNoneOpen = errors.New("No iOS Simulator is open. Run this in a terminal: `" + OpenOne + "`. When its Home Screen shows, ask again.")
	// ErrXcodeWaits is an Xcode whose simctl does not answer: most often it was never opened, or its licence is not accepted.
	ErrXcodeWaits = errors.New("Xcode could not list its simulators. Open Xcode once, accept anything it asks, then ask again.")
)

// OpenOne is the command that opens a simulator.
const OpenOne = `open -a Simulator 2>/dev/null || open -a "Device Hub"`

// listWithin bounds one question about the simulators, the first of which may start Apple's own service for them.
const listWithin = 20 * time.Second

// HasXcode says whether this is a Mac with an Xcode, selected or not.
func (h *Helper) HasXcode(ctx context.Context) bool {
	if h.on.goos != "darwin" {
		return false
	}
	_, err := h.on.xcode(ctx)
	return err == nil
}

// Simctl runs one of simctl's commands, and answers what it printed as its answer.
func (h *Helper) Simctl(ctx context.Context, args ...string) ([]byte, error) {
	if h.on.goos != "darwin" {
		return nil, ErrNeedsAMac
	}
	xcode, err := h.on.xcode(ctx)
	if err != nil {
		return nil, err
	}
	return h.on.read(ctx, xcode.environment(), "/usr/bin/xcrun", append([]string{"simctl"}, args...)...)
}

// Open is the iOS simulators that are running, and never none without an error that says why.
func (h *Helper) Open(ctx context.Context) ([]Simulator, error) {
	ctx, done := context.WithTimeout(ctx, listWithin)
	defer done()
	var listed struct {
		Devices map[string][]struct{ UDID, Name, State string }
	}
	if err := h.listed(ctx, &listed, "devices", "booted"); err != nil {
		return nil, err
	}
	var open []Simulator
	for runtime, devices := range listed.Devices {
		_, version, ios := strings.Cut(runtime, ".SimRuntime.iOS-") // and not a watch or a television
		for _, d := range devices {
			if ios && d.State == "Booted" && udidShape.MatchString(d.UDID) {
				open = append(open, Simulator{UDID: d.UDID, Name: d.Name, IOS: strings.ReplaceAll(version, "-", ".")})
			}
		}
	}
	if len(open) > 0 {
		return open, nil
	}
	var runtimes struct {
		Runtimes []struct {
			Identifier  string
			IsAvailable bool
		}
	}
	if err := h.listed(ctx, &runtimes, "runtimes"); err != nil {
		return nil, err
	}
	for _, r := range runtimes.Runtimes {
		if r.IsAvailable && strings.Contains(r.Identifier, ".SimRuntime.iOS-") {
			return nil, ErrNoneOpen
		}
	}
	return nil, ErrNoIOS
}

func (h *Helper) listed(ctx context.Context, into any, what ...string) error {
	said, err := h.Simctl(ctx, append([]string{"list", "-j"}, what...)...)
	if errors.Is(err, ErrNoXcode) || errors.Is(err, ErrNeedsAMac) {
		return err
	}
	if err != nil || json.Unmarshal(said, into) != nil {
		return ErrXcodeWaits
	}
	return nil
}

// Sweep ends a helper that an agent left on sim when it was killed, and takes it off. found says whether there was one. ONLY WHO HOLDS THE
// SIMULATOR may ask: a helper on one that somebody else holds is in use.
func (h *Helper) Sweep(ctx context.Context, sim Simulator) (found bool, err error) {
	if _, err := h.Simctl(ctx, "get_app_container", sim.UDID, BundleID); err != nil {
		return false, ctx.Err() // it is not there
	}
	_, _ = h.Simctl(ctx, "terminate", sim.UDID, BundleID) // which fails when it is there and does not run
	_, err = h.Simctl(ctx, "uninstall", sim.UDID, BundleID)
	return true, err
}

// ── A BUILD THAT FAILED, FOR doctor ──────────────────────────────────────────────────────────────────────────────────
//
// The build fails in the program the AI tool started, and the person reads doctor in another one. So the reason is kept beside the built helpers,
// until a build works.

const failure = "why-the-last-build-failed.txt"

func (h *Helper) keepFailure(err error) {
	path := filepath.Join(h.folder, failure)
	var failed *BuildFailed
	switch {
	case err == nil:
		_ = os.Remove(path)
	case errors.As(err, &failed):
		_ = os.WriteFile(path, []byte(failed.Reason+"\n"), 0o600) // in a folder that is this account's alone
	}
}

// LastFailure is the first thing Xcode complained about in the last build, "" when that one worked or there was none.
func (h *Helper) LastFailure() string {
	said, _ := os.ReadFile(filepath.Join(h.folder, failure))
	return strings.TrimSpace(string(said))
}
