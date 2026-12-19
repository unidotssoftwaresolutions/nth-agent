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

// THE WHOLE ID OF EVERY PHONE IS IN THE TABLE: it is what `mcp --device` takes, and a name may be cut short.
func TestDevicesShowsTheIdThatDeviceTakes(t *testing.T) {
	const long = "00008030001A2B3C4D5E6F7000008030001A2B3C"
	var out strings.Builder
	if err := render.Human(&out, []inventory.Outcome{
		inventory.Answered(inventory.Android, []inventory.Offerable{{ID: "R5CT30ABCDE", Model: "SM-A546B"}}, nil),
		inventory.Answered(inventory.IOS, []inventory.Offerable{{ID: long}}, nil)}, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"R5CT30ABCDE", long} {
		if strings.Count(out.String(), "  "+id+"\n") != 1 {
			t.Errorf("%s does not end one line:\n%s", id, out.String())
		}
	}
}

// With no phone, `devices` says what to do about it, unless somebody said what this computer is for.
func TestDevicesWithNoPhoneSaysTheNextStep(t *testing.T) {
	none := []inventory.Outcome{inventory.Answered(inventory.Android, nil, nil), inventory.Answered(inventory.IOS, nil, nil)}
	for _, d := range []platforms.Decision{{}, {By: platforms.Told, Android: true, IOS: true}} {
		var out strings.Builder
		if err := render.StyledFor(&out, ui.Mode{}, d, none, nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(strings.Join(strings.Fields(out.String()), " "), android.NoPhone); got != map[bool]int{true: 0, false: 1}[d.Decided()] {
			t.Errorf("decided %v: said %d times:\n%s", d.Decided(), got, out.String())
		}
	}
}

// "Only if you test" was not true of somebody whose AI tool sent them here.
func TestAnAndroidThatCannotBeCheckedMattersToAnAIToolToo(t *testing.T) {
	var out strings.Builder
	if err := render.Human(&out, []inventory.Outcome{inventory.CouldNotAsk(inventory.Android, android.NotInstalled, "install it")}, nil); err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(strings.Fields(out.String()), " "); !strings.Contains(said, "for tests or from your AI tool.") || !strings.Contains(said, "→ install it") {
		t.Error(out.String())
	}
}
