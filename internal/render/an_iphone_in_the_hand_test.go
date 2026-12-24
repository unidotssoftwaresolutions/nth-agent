package render_test

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/render"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// THE PHONE THAT IS THERE COMES FIRST. WAS: Android first, always, so an iPhone on the cable came after how to turn on USB debugging.
// On a computer somebody decided about, nothing moves.
func TestThePhoneThatIsThereIsSaidFirst(t *testing.T) {
	iPhone := inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: "00008140-0000C0FFEE0000A1", Model: "Ada's iPhone", OsVersion: "27.2"}}, nil)
	noAndroid := inventory.Answered(inventory.Android, nil, nil)
	for _, c := range []struct {
		name    string
		decided platforms.Decision
		android inventory.Outcome
		first   string
	}{
		{"nobody decided", platforms.Decision{}, noAndroid, "iPhone: 1 usable"},
		{"nobody decided, and adb is not here", platforms.Decision{}, inventory.CouldNotAsk(inventory.Android, android.NotInstalled, "install it"), "iPhone: 1 usable"},
		{"somebody did", platforms.Decision{By: platforms.Told, Android: true, IOS: true}, noAndroid, "Android: no devices attached"},
	} {
		outcomes := []inventory.Outcome{c.android, iPhone}
		var out strings.Builder
		if err := render.StyledFor(&out, ui.Mode{}, c.decided, outcomes, nil); err != nil {
			t.Fatal(err)
		}
		if first, _, _ := strings.Cut(out.String(), "\n"); !strings.Contains(first, c.first) || !strings.Contains(out.String(), "Android: ") {
			t.Errorf("%s: want %q first:\n%s", c.name, c.first, out.String())
		}
		if strings.Contains(strings.Join(strings.Fields(out.String()), " "), android.NoPhone) {
			t.Errorf("%s: it says how to connect an Android phone:\n%s", c.name, out.String())
		}
		if outcomes[1].Platform() != inventory.IOS {
			t.Errorf("%s: the caller's own list was changed", c.name)
		}
	}
}
