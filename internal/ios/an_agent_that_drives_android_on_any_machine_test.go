package ios_test

import (
	"context"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
)

// iOS ON WINDOWS IS NEVER PROBED (AN_AGENT_THAT_DRIVES_ANDROID_ON_ANY_MACHINE): the probe answers that iOS needs a Mac
// without asking usbmuxd anything — on macOS it asks as before. AMENDED (AN_AGENT_ANYONE_CAN_SET_UP): Linux answers as Windows
// does. WAS: on Linux it asked, and a Linux computer was told to install usbmuxd for phones it can never drive.
func TestOffAMacTheIOSProbeNeverRuns(t *testing.T) {
	asked := 0
	list := func(context.Context) ([]ios.Device, error) { asked++; return nil, nil }

	for _, system := range []string{"windows", "linux"} {
		outcome := ios.Probe{List: list, Enabled: true, System: system}.Outcome(context.Background())
		if asked != 0 {
			t.Fatalf("usbmuxd was asked %d times on %s", asked, system)
		}
		if !outcome.IsNotAsked() || outcome.NotHereBecause() != "needs a Mac" || outcome.IsCouldNotAsk() {
			t.Fatalf("iOS on %s is not asked, because it needs a Mac — never a failure: %+v", system, outcome)
		}
	}

	for _, system := range []string{"darwin", ""} {
		asked = 0
		outcome := ios.Probe{List: list, Enabled: true, System: system}.Outcome(context.Background())
		if asked != 1 || !outcome.IsAnswered() || outcome.NotHereBecause() != "" {
			t.Fatalf("on %s the probe asks usbmuxd as before: asked %d, %+v", system, asked, outcome)
		}
	}
}
