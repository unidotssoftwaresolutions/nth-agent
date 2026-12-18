package doctor_test

import (
	"context"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/liveview"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ONE OPENING ON EVERY SYSTEM (AN_AGENT_0_6_1_WHOSE_TESTS_PASS_ON_WINDOWS). What to do about a program that holds something
// the agent needs opens with the same words on macOS, Linux and Windows; only the command after them is the system's own.
// Every system is named here and none is the host's, so words that part on one of them fail on whatever computer runs this.
// Before it, Windows alone said "see which process holds port": every test passed on a Mac, and two failed on the Windows runner.
func TestWhatToDoAboutAHeldPortOpensAlikeOnEverySystem(t *testing.T) {
	nobody := func(int) (int, string, bool) { return 0, "", false }
	iphone := []inventory.Outcome{inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: "00008030"}}, nil)}
	for system, command := range map[string]string{"darwin": "lsof ", "linux": "lsof ", "windows": "netstat "} {
		env := watchableMachine()
		env.System = system
		env.IosLocalPortStatus = func(context.Context, uint16) wda.RunnerStatus { return wda.RunnerStatus{State: wda.RunnerUnknown} }
		report := doctor.Diagnose(context.Background(), env, iphone)
		adb, whose := android.WhoseServer(&localconn.NotThisAccount{What: "adb's server", Address: "127.0.0.1:5037", UID: 1002, Found: true})
		if !whose {
			t.Fatal("instrument guard: another account's adb server was not read as one")
		}
		for _, c := range []struct{ about, opens, says string }{
			{"a live view's port", "see what holds port 31002: " + command, liveview.FreePortRemedy(system, 31002, nobody)},
			{"a WebDriverAgent port", "see what holds it: " + command, find(t, report, "iOS WebDriverAgent port").Remedy},
			{"adb's server", "First see which account it is (`", adb.Remedy(system)},
		} {
			if !strings.HasPrefix(c.says, c.opens) {
				t.Errorf("%s, %s: opens %q on every system, got %q", system, c.about, c.opens, c.says)
			}
		}
		// THE DOCTOR SPEAKS FOR THE SYSTEM IT WAS GIVEN, never the host's. Held to the command alone: judged for Windows on
		// Windows, it asks the real kernel who holds the port, and may name a program instead.
		if says := liveViewChecks(report)["live view 00008030"].Remedy; says == "" || strings.Contains(says, "lsof ") != (command == "lsof ") {
			t.Errorf("%s: the doctor's live view line is worded for another system: %q", system, says)
		}
	}
}
