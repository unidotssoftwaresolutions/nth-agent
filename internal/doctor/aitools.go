package doctor

import (
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// AITools is whether the person's own AI tool can drive a phone here through `nth-agent mcp`, in one line. It needs adb and an Android
// phone or emulator, and nothing else: no Appium, no account, no workspace.
type AITools struct {
	Ready bool   `json:"ready"`
	Says  string `json:"says"`
}

// AIToolsHere reads it from the same look at this computer's phones the rest of the report is made from.
func AIToolsHere(outcomes []inventory.Outcome) *AITools {
	for _, o := range outcomes {
		if o.Platform() != inventory.Android {
			continue
		}
		withheld := false
		for _, n := range o.Notes() {
			withheld = withheld || n.Withheld()
		}
		switch {
		case o.IsNotAsked():
			return &AITools{Says: "not checked: they drive Android phones, and this computer is not set for those."}
		case o.IsCouldNotAsk():
			return &AITools{Says: "cannot drive a phone here yet: " + strings.TrimSuffix(o.Reason(), ".") + "."}
		case len(o.Offerable()) > 0:
			return &AITools{Ready: true, Says: "can drive the Android phone here. To connect yours: " + command.Line("mcp setup")}
		case withheld:
			return &AITools{Says: "can drive the Android phone here once it is unlocked."}
		}
		return &AITools{Says: "can drive an Android phone here once one is connected and ready, or an emulator runs."}
	}
	return nil
}

func writeAITools(say func(...string), m ui.Mode, a *AITools, width int) {
	if a == nil {
		return
	}
	if a.Ready {
		say(m.Marked(ui.MarkOK, "AI tools: "+a.Says, m.Good, width)...)
		return
	}
	say(m.Marked(ui.MarkNote, "AI tools: "+a.Says, m.Dim, width)...)
}
