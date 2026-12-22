package doctor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// aMac is a Mac's simulators as doctor asks about them.
type aMac struct {
	why     error // why none is open
	built   bool
	failure string
}

func (m aMac) HasXcode(context.Context) bool { return m.why != simhelper.ErrNoXcode }
func (m aMac) Open(context.Context) ([]simhelper.Simulator, error) {
	if m.why != nil {
		return nil, m.why
	}
	return []simhelper.Simulator{{UDID: "11111111-2222-3333-4444-555555555555", Name: "iPhone 17", IOS: "26.2"}}, nil
}
func (m aMac) Built(context.Context) (bool, error) { return m.built, nil }
func (m aMac) LastFailure() string                 { return m.failure }

var forIPhones = platforms.Decision{By: platforms.Told, IOS: true}

func TestTheDoctorSaysWhetherAnAIToolCanUseAnIOSSimulator(t *testing.T) {
	for _, c := range []struct {
		name  string
		mac   aMac
		ready bool
		says  string
	}{
		// AMENDED (0.10.1). WAS: "cannot use an iOS simulator yet. …", and a real iPhone, which needs Xcode as much, was not named.
		{"no Xcode", aMac{why: simhelper.ErrNoXcode}, false, "cannot use an iPhone or an iOS simulator yet. Xcode is not on this Mac. Install it from the App Store, open it once, then ask again."},
		{"no iOS version", aMac{why: simhelper.ErrNoIOS}, false,
			"cannot use an iOS simulator yet. Xcode has no iOS simulator yet. In Xcode, open Settings > Components and get an iOS version. Then ask again."},
		{"Xcode was never opened", aMac{why: simhelper.ErrXcodeWaits}, false,
			"cannot use an iOS simulator yet. Xcode could not list its simulators. Open Xcode once, accept anything it asks, then ask again."},
		{"none open", aMac{why: simhelper.ErrNoneOpen}, false, "can use an iOS simulator once one is open."},
		{"the helper is not built", aMac{}, true, "ready. The first use builds a small helper app, about a minute."},
		{"the build failed", aMac{failure: "no such module 'XCTest'"}, false,
			"cannot use an iOS simulator yet. Xcode could not build the small helper app: no such module 'XCTest'. Open Xcode once, accept anything it asks, then ask again."},
		{"the helper is built", aMac{built: true}, true, "can use iPhone 17, the iOS simulator that is open."},
	} {
		for _, asAITools := range []bool{false, true} { // beside the other line, and where that one leads
			r := doctor.Report{AITools: &doctor.AITools{Says: "cannot use a phone here yet."}, RunsUnasked: asAITools}
			r.ForSimulators(t.Context(), "darwin", forIPhones, c.mac)
			if a := r.AIToolsOnIOS; a == nil || a.Ready != c.ready || a.Says != c.says {
				t.Fatalf("%s: %+v", c.name, a)
			}
			// NO APP THIS MAC MAY NOT HAVE: Xcode 27.2 has no Simulator app, and an older Xcode no Device Hub.
			if says := r.AIToolsOnIOS.Says; strings.Contains(says, "Simulator app") || strings.Contains(says, "Device Hub") || strings.Contains(says, "open -a") {
				t.Errorf("%s names an app: %q", c.name, says)
			}
			for _, why := range []bool{false, true} {
				var out bytes.Buffer
				if err := doctor.Human(&out, r, doctor.Options{Why: why}); err != nil {
					t.Fatal(err)
				}
				if said := strings.Join(strings.Fields(out.String()), " "); strings.Count(said, "AI tools on iOS: "+c.says) != 1 {
					t.Errorf("%s, why = %v:\n%s", c.name, why, out.String())
				}
			}
			if doctor.ExitCode(r) != doctor.ExitCode(doctor.Report{}) {
				t.Errorf("%s changes the exit code", c.name)
			}
		}
	}
}

// Nobody who has no use for the line reads it, and --json has no field of it either.
//
// AMENDED (0.10.1): a Mac without Xcode has the line, unless somebody set it for Android phones alone. WAS: only one set for iPhones had it, so
// somebody with an iPhone and a new Mac read of adb alone.
func TestTheSimulatorsLineIsThereOnlyWhereItMeansSomething(t *testing.T) {
	undecided, system := platforms.Decision{By: platforms.Undecided}, platforms.Decision{By: platforms.System, Android: true}
	with, without := aMac{}, aMac{why: simhelper.ErrNoXcode}
	for _, c := range []struct {
		name, system string
		d            platforms.Decision
		mac          aMac
		there        bool
	}{
		{"a Mac with Xcode", "darwin", undecided, with, true},
		{"a Mac without", "darwin", undecided, without, true},
		{"a Mac without, set for Android phones", "darwin", platforms.Decision{By: platforms.Told, Android: true}, without, false},
		{"a Mac without, whose workspace tests Android phones", "darwin", platforms.Decision{By: platforms.Farm, Android: true}, without, false},
		{"a Mac without, and --skip ios", "darwin", platforms.Decision{By: platforms.Skipped, Android: true}, without, false},
		{"a Mac without, set for iPhones", "darwin", forIPhones, without, true},
		{"a Mac with Xcode, set for Android phones", "darwin", platforms.Decision{By: platforms.Told, Android: true}, with, false},
		{"Linux", "linux", system, with, false},
		{"Windows", "windows", system, with, false},
		{"Linux without", "linux", undecided, without, false},
		{"Windows without", "windows", undecided, without, false},
	} {
		var r doctor.Report
		r.ForSimulators(t.Context(), c.system, c.d, c.mac)
		b, err := json.Marshal(r)
		if err != nil || (r.AIToolsOnIOS != nil) != c.there || strings.Contains(string(b), "aiToolsOnIOS") != c.there {
			t.Errorf("%s: %v %s", c.name, err, b)
		}
	}
}

// On a Mac without Xcode that nobody set for anything, the line is short, says "too", and asks for Xcode only for those: it stands under the step for
// an Android phone, whose owner needs no Xcode.
func TestAMacWithoutXcodeHearsThatAnIPhoneCanBeUsedToo(t *testing.T) {
	var r doctor.Report
	r.ForSimulators(t.Context(), "darwin", platforms.Decision{}, aMac{why: simhelper.ErrNoXcode})
	const says = "can use an iPhone or an iOS simulator too. For those, install Xcode from the App Store first and open it once."
	if a := r.AIToolsOnIOS; a == nil || a.Ready || a.Says != says || a.Command != "" {
		t.Errorf("%+v", a)
	}
}
