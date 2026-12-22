package doctor

import (
	"context"
	"errors"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// Simulators is what doctor asks of a Mac about its iOS simulators (simhelper.Helper). It reads: nothing is built, started or opened.
type Simulators interface {
	HasXcode(ctx context.Context) bool
	Open(ctx context.Context) ([]simhelper.Simulator, error)
	Built(ctx context.Context) (bool, error)
	LastFailure() string
}

// ForSimulators adds the line about what an AI tool can do with the iOS simulators of this Mac.
//
// IT IS THERE ONLY WHERE IT CAN MEAN SOMETHING: on a Mac. Every other computer's report has no word of it, and neither has that of a computer
// somebody set for Android phones alone.
//
// A MAC WITHOUT XCODE HAS IT TOO (0.10.1), and there it speaks of iPhones as well. WAS: only one set for iPhones had it, so somebody with an iPhone
// and a new Mac read of Android phones and adb alone.
func (r *Report) ForSimulators(ctx context.Context, system string, d platforms.Decision, here Simulators) {
	set := d.Decided() && d.By != platforms.System
	if system != "darwin" || set && !d.For(inventory.IOS) {
		return
	}
	if !set && !here.HasXcode(ctx) {
		r.AIToolsOnIOS = &AITools{Says: simhelper.IOSToo}
		return
	}
	r.AIToolsOnIOS = simulatorsHere(ctx, here)
}

// simulatorsHere is the line: the fact, and then the one step the AI tool is told too.
func simulatorsHere(ctx context.Context, here Simulators) *AITools {
	const cannot = "cannot use an iOS simulator yet. "
	open, err := here.Open(ctx)
	switch {
	case errors.Is(err, simhelper.ErrNoXcode):
		return &AITools{Says: "cannot use an iPhone or an iOS simulator yet. Xcode is not on this Mac. Install it from the App Store, open it once, then ask again."}
	case errors.Is(err, simhelper.ErrNoneOpen):
		return &AITools{Says: "can use an iOS simulator once one is open."}
	case err != nil:
		return &AITools{Says: cannot + err.Error()}
	}
	built, err := here.Built(ctx)
	switch why := here.LastFailure(); {
	case err == nil && built:
		return &AITools{Ready: true, Says: "can use " + open[0].Name + ", the iOS simulator that is open."}
	case why != "":
		return &AITools{Says: cannot + "Xcode could not build the small helper app: " + fullStop(why) + " Open Xcode once, accept anything it asks, then ask again."}
	}
	return &AITools{Ready: true, Says: "ready. The first use builds a small helper app, about a minute."}
}

func fullStop(s string) string {
	if s == "" || s[len(s)-1] == '.' {
		return s
	}
	return s + "."
}

func writeSimulators(say func(...string), m ui.Mode, a *AITools, width int) {
	if a == nil {
		return
	}
	mark, style := ui.MarkNote, m.Dim
	if a.Ready {
		mark, style = ui.MarkOK, m.Good
	}
	say(m.Marked(mark, "AI tools on iOS: "+a.Says, style, width)...)
}
