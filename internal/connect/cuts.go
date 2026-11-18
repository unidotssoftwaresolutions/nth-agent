package connect

import (
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// A_REPORT_TOO_LONG_TO_HEAR — WHAT THIS AGENT CUT SO THE FARM WOULD TAKE ITS REPORT IS SAID, once per change.
//
// The client fits every registration and heartbeat to the farm's caps before sending it (farm/fit.go): a phone that
// reports a name past its cap, or a tool's error past a sentence's, would otherwise make the farm refuse the whole report,
// every tick. A cut is a fact about this machine a person may want to see; it is said when it first happens and again only
// when what is cut changes, never every heartbeat.
func (n *narrator) cutSayer() func(route string, cuts []farm.Cut) {
	said := map[string]string{}
	return func(route string, cuts []farm.Cut) {
		items := make([]string, len(cuts))
		for i, c := range cuts {
			items[i] = c.String()
		}
		key := strings.Join(items, "; ")
		if said[route] == key {
			return
		}
		said[route] = key
		n.problem(ui.Problem{Level: ui.LevelLook,
			What:  "this machine's " + route + " was cut to fit the farm's limits before it was sent",
			Items: items,
			Why:   "The farm refuses a whole report with one field past its limit; the cut fields end with an ellipsis there.",
			Do:    "nothing, unless a phone's name looks wrong on the farm — then tell your operator which phone"})
	}
}
