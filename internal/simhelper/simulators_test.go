package simhelper

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// listing is a Mac whose simctl lists so: the simulators that run, and the iOS versions Xcode has.
func listing(t *testing.T, devices, runtimes string, refusal error) *Helper {
	t.Helper()
	h, _ := helperOn(t)
	h.on.read = func(_ context.Context, env []string, _ string, args ...string) ([]byte, error) {
		if environmentOf(env, "DEVELOPER_DIR") != "/Xcode" {
			t.Error("simctl was not pointed at the Xcode that was found")
		}
		if strings.Contains(strings.Join(args, " "), "runtimes") {
			return []byte(runtimes), refusal
		}
		return []byte(devices), refusal
	}
	return h
}

func TestTheSimulatorsThatRunAreFoundAndNothingElse(t *testing.T) {
	const devices = `{"devices":{
		"com.apple.CoreSimulator.SimRuntime.iOS-26-2":[{"udid":"11111111-2222-3333-4444-555555555555","name":"iPhone 17","state":"Booted"},
			{"udid":"11111111-2222-3333-4444-666666666666","name":"iPhone Air","state":"Shutting Down"}],
		"com.apple.CoreSimulator.SimRuntime.watchOS-26-2":[{"udid":"11111111-2222-3333-4444-777777777777","name":"A watch","state":"Booted"}]}}`
	open, err := listing(t, devices, "", nil).Open(t.Context())
	if err != nil || len(open) != 1 || open[0] != (Simulator{UDID: "11111111-2222-3333-4444-555555555555", Name: "iPhone 17", IOS: "26.2"}) {
		t.Fatalf("%v %+v", err, open)
	}
}

func TestWhyThereIsNoSimulatorToUse(t *testing.T) {
	const none = `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-26-2":[]}}`
	const has = `{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-2","isAvailable":true}]}`
	for _, c := range []struct {
		name, devices, runtimes string
		refusal                 error
		want                    error
		says                    string
	}{
		{"none is open", none, has, nil, ErrNoneOpen, "No iOS Simulator is open. Run this in a terminal: `open -a Simulator 2>/dev/null || open -a \"Device Hub\"`. When its Home Screen shows, ask again."},
		{"no iOS version", `{"devices":{}}`, `{"runtimes":[]}`, nil, ErrNoIOS, "Xcode has no iOS simulator yet. In Xcode, open Settings > Components and get an iOS version. Then ask again."},
		{"a version that cannot be used", none, strings.Replace(has, "true", "false", 1), nil, ErrNoIOS, ErrNoIOS.Error()},
		{"only another system's", `{"devices":{}}`, strings.Replace(has, "iOS", "tvOS", 1), nil, ErrNoIOS, ErrNoIOS.Error()},
		{"Xcode was never opened", "", "", errors.New("exit status 69"), ErrXcodeWaits, "Xcode could not list its simulators. Open Xcode once, accept anything it asks, then ask again."},
		{"an answer that is none", "?", "", nil, ErrXcodeWaits, ErrXcodeWaits.Error()},
	} {
		if _, err := listing(t, c.devices, c.runtimes, c.refusal).Open(t.Context()); !errors.Is(err, c.want) || err.Error() != c.says {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	h := listing(t, "", "", nil)
	h.on.xcode = func(context.Context) (xcode, error) { return xcode{}, ErrNoXcode }
	if _, err := h.Open(t.Context()); !errors.Is(err, ErrNoXcode) || h.HasXcode(t.Context()) {
		t.Errorf("without Xcode: %v", err)
	}
	h.on.goos = "linux"
	if _, err := h.Open(t.Context()); !errors.Is(err, ErrNeedsAMac) || h.HasXcode(t.Context()) {
		t.Errorf("not a Mac: %v", err)
	}
}

// A helper an agent left when it was killed is ended and taken off, and a simulator without one is left alone.
func TestALeftoverHelperIsEndedAndTakenOff(t *testing.T) {
	for _, there := range []bool{true, false} {
		h, _ := helperOn(t)
		var did []string
		h.on.read = func(_ context.Context, _ []string, _ string, args ...string) ([]byte, error) {
			did = append(did, strings.Join(args[1:], " "))
			if !there {
				return nil, errors.New("No such file or directory")
			}
			return nil, nil
		}
		found, err := h.Sweep(t.Context(), aSimulator)
		want := "get_app_container " + aSimulator.UDID + " " + BundleID
		if there {
			want += "; terminate " + aSimulator.UDID + " " + BundleID + "; uninstall " + aSimulator.UDID + " " + BundleID
		}
		if err != nil || found != there || strings.Join(did, "; ") != want {
			t.Errorf("there = %v: %v, found = %v, did %v", there, err, found, did)
		}
	}
}

// Why a build failed is kept for doctor, which another program is, until a build works.
func TestWhyTheLastBuildFailedIsKeptUntilOneWorks(t *testing.T) {
	h, mac := helperOn(t)
	if said := h.LastFailure(); said != "" {
		t.Errorf("before any build: %q", said)
	}
	mac.buildErr = "/x/y.m:3:1: error: no such thing\n"
	_ = h.Build(t.Context())
	another := &Helper{folder: h.folder}
	if said := another.LastFailure(); said != "no such thing" {
		t.Errorf("after one that failed: %q", said)
	}
	mac.buildErr = ""
	if err := h.Build(t.Context()); err != nil || another.LastFailure() != "" {
		t.Errorf("after one that worked: %v, %q", err, another.LastFailure())
	}
}

// A first start may be slower than its limit on a Mac that is busy with a simulator it has just opened. The second one answers then.
func TestAFirstStartThatRunsOutOfTimeIsFollowedByOneThatAnswers(t *testing.T) {
	h, mac := helperOn(t, "silent", "answers")
	h.on.patience = 2 * time.Second
	running, err := h.Start(t.Context(), aSimulator)
	if err != nil {
		t.Fatal(err)
	}
	if err := running.LetGo(t.Context()); err != nil {
		t.Fatal(err)
	}
	mac.did("build", "install", "launch", "terminate", "launch", "terminate", "uninstall")
}

// A caller who gives up as the helper is being put on the simulator leaves none there.
func TestAnInstallThatFailsLeavesNothingBehind(t *testing.T) {
	h, mac := helperOn(t, "answers")
	mac.refuses = "install"
	if _, err := h.Start(t.Context(), aSimulator); err == nil {
		t.Fatal("it started")
	}
	mac.did("build", "install", "uninstall")
}

// An answer that is read holds no remark a tool made beside it.
func TestWhatIsReadHoldsNoRemarks(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no shell here")
	}
	said, err := read(t.Context(), []string{"PATH=/usr/bin:/bin"}, "/bin/sh", "-c", "echo answer; echo a remark >&2")
	if err != nil || string(said) != "answer\n" {
		t.Errorf("%v %q", err, said)
	}
	if _, err := read(t.Context(), []string{"PATH=/usr/bin:/bin"}, "/bin/sh", "-c", "echo why >&2; exit 1"); err == nil || err.Error() != "why" {
		t.Errorf("a failure is called %v", err)
	}
}
