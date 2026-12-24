package doctor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// cabled is the iPhones on a Mac's cable as doctor asks about them.
type cabled struct {
	phones []simhelper.Phone
	why    error            // why there is none
	not    map[string]error // by name, why its helper is not ready
}

func (c cabled) Phones(context.Context) ([]simhelper.Phone, error)     { return c.phones, c.why }
func (c cabled) PhoneReady(_ context.Context, p simhelper.Phone) error { return c.not[p.Name] }

const setupCommand = "npx nthcase-agent@latest setup-ios"

func anIPhone(name string) simhelper.Phone {
	return simhelper.Phone{UDID: "00008140-0000C0FFEE0000A1", Name: name, IOS: "27.2", Trusts: true, DeveloperMode: true}
}

func TestTheDoctorSaysWhetherAnAIToolCanUseTheIPhoneOnTheCable(t *testing.T) {
	const cannot = "cannot use a real iPhone yet. "
	needs := &simhelper.NotSetUp{Says: "Ada's iPhone needs a small helper app first."}
	off := anIPhone("Ada's iPhone")
	off.DeveloperMode = false
	for _, c := range []struct {
		name  string
		here  cabled
		ready bool
		says  string
	}{
		{"ready", cabled{phones: []simhelper.Phone{anIPhone("Ada's iPhone")}}, true, "can use Ada's iPhone."},
		{"no helper", cabled{phones: []simhelper.Phone{anIPhone("Ada's iPhone")}, not: map[string]error{"Ada's iPhone": needs}}, false,
			cannot + "Ada's iPhone needs a small helper app first. Run: " + setupCommand},
		{"Developer Mode off", cabled{phones: []simhelper.Phone{off}}, false,
			cannot + "Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts. After that, unlock it and confirm. Then run: " + setupCommand},
		{"no answer", cabled{phones: []simhelper.Phone{anIPhone("")}, not: map[string]error{"": errors.New("exit 1 for 00008140-0000C0FFEE0000A1")}}, false,
			cannot + "Whether the helper app is on this iPhone could not be read. Run: " + setupCommand},
		{"two, and the second is ready", cabled{phones: []simhelper.Phone{anIPhone("Ada's iPhone"), anIPhone("Ada's old iPhone")}, not: map[string]error{"Ada's iPhone": needs}}, true,
			"can use Ada's old iPhone."},
		{"two, and none is", cabled{phones: []simhelper.Phone{anIPhone("Ada's iPhone"), off}, not: map[string]error{"Ada's iPhone": needs}}, false,
			cannot + "Ada's iPhone needs a small helper app first. Run: " + setupCommand},
	} {
		for _, asAITools := range []bool{false, true} {
			r := doctor.Report{AITools: &doctor.AITools{Says: "cannot use a phone here yet."}, RunsUnasked: asAITools}
			r.ForIPhones(t.Context(), "darwin", forIPhones, c.here, setupCommand)
			if a := r.AIToolsOnIPhone; a == nil || a.Ready != c.ready || a.Says != c.says {
				t.Fatalf("%s: %+v", c.name, a)
			}
			for _, why := range []bool{false, true} {
				var out bytes.Buffer
				if err := doctor.Human(&out, r, doctor.Options{Why: why}); err != nil {
					t.Fatal(err)
				}
				if said := strings.Join(strings.Fields(out.String()), " "); strings.Count(said, "AI tools on a real iPhone: "+c.says) != 1 {
					t.Errorf("%s, why = %v:\n%s", c.name, why, out.String())
				}
			}
			if doctor.ExitCode(r) != doctor.ExitCode(doctor.Report{}) {
				t.Errorf("%s changes the exit code", c.name)
			}
		}
	}
}

func TestTheIPhoneLineIsThereOnlyWithAnIPhoneOnAMac(t *testing.T) {
	undecided := platforms.Decision{By: platforms.Undecided}
	one := cabled{phones: []simhelper.Phone{anIPhone("Ada's iPhone")}}
	for _, c := range []struct {
		name, system string
		d            platforms.Decision
		here         cabled
		there        bool
	}{
		{"one", "darwin", undecided, one, true},
		{"none", "darwin", undecided, cabled{why: &simhelper.Step{Says: "No iPhone."}}, false},
		{"none, set for iPhones", "darwin", forIPhones, cabled{why: &simhelper.Step{Says: "No Xcode."}}, false},
		{"one, set for Android phones", "darwin", platforms.Decision{By: platforms.Told, Android: true}, one, false},
		{"Linux", "linux", undecided, one, false},
		{"Windows", "windows", undecided, one, false},
	} {
		var r doctor.Report
		r.ForIPhones(t.Context(), c.system, c.d, c.here, setupCommand)
		b, err := json.Marshal(r)
		if err != nil || (r.AIToolsOnIPhone != nil) != c.there || strings.Contains(string(b), "aiToolsOnIPhone") != c.there {
			t.Errorf("%s: %v %s", c.name, err, b)
		}
	}
}
