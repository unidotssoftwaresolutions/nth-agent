package doctor

import (
	"context"
	"errors"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// IPhones is what doctor asks about the real iPhones on this Mac's cable (simhelper.Helper). It reads: nothing is built, installed or started.
type IPhones interface {
	Phones(ctx context.Context) ([]simhelper.Phone, error)
	PhoneReady(ctx context.Context, p simhelper.Phone) error
}

// ForIPhones adds the line about what an AI tool can do with a real iPhone. setup is the command that sets one up.
//
// IT IS THERE ONLY WHERE AN IPHONE IS ATTACHED to a Mac with Xcode, and this computer was not set for Android phones alone. connect's lines
// about the same iPhone are about another thing, a test run for the farm, and stay as they are.
func (r *Report) ForIPhones(ctx context.Context, system string, d platforms.Decision, here IPhones, setup string) {
	if system != "darwin" || d.Decided() && d.By != platforms.System && !d.For(inventory.IOS) {
		return
	}
	phones, err := here.Phones(ctx)
	if err != nil || len(phones) == 0 {
		return
	}
	// One line, also for several iPhones: the first that is ready, or else what the first of them needs.
	for _, p := range phones {
		says := phoneSays(ctx, here, p, setup)
		if r.AIToolsOnIPhone == nil || says.Ready {
			r.AIToolsOnIPhone = says
		}
		if says.Ready {
			return
		}
	}
}

func phoneSays(ctx context.Context, here IPhones, p simhelper.Phone, setup string) *AITools {
	const cannot = "cannot use a real iPhone yet. "
	run := " Run: " + setup
	err := p.Usable()
	if err != nil {
		return &AITools{Says: cannot + err.Error() + " Then run: " + setup}
	}
	err = here.PhoneReady(ctx, p)
	var not *simhelper.NotSetUp
	switch {
	case err == nil:
		return &AITools{Ready: true, Says: "can use " + p.Called() + "."}
	case errors.As(err, &not):
		return &AITools{Says: cannot + not.Says + run}
	}
	return &AITools{Says: cannot + "Whether the helper app is on " + p.Called() + " could not be read." + run}
}

func writeIPhones(say func(...string), m ui.Mode, a *AITools, width int) {
	if a == nil {
		return
	}
	mark, style := ui.MarkNote, m.Dim
	if a.Ready {
		mark, style = ui.MarkOK, m.Good
	}
	say(m.Marked(mark, "AI tools on a real iPhone: "+a.Says, style, width)...)
}
