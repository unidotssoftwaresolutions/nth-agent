package main

import (
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// On Linux and Windows, and on a Mac without Xcode that is for Android phones alone, a person reads 0.8.1's words: the records of 0.8.1 hold them
// (internal/drive). On a Mac with Xcode they read a title that names both, and three lines more.
//
// AMENDED (0.10.1): A MAC WITHOUT XCODE HEARS OF IPHONES, in one line more than 0.8.1 said. WAS: 0.8.1's words there too, so somebody with an iPhone
// and a new Mac was told of Android phones and adb alone, and could install adb for nothing or think that no iPhone is supported.
func TestIPhonesAndSimulatorsAreNamedOnlyOnAMac(t *testing.T) {
	served := []string{"npx", "-y", "nthcase-agent@latest", "mcp"}
	const adb = "Install adb first."
	androidAlone := []platforms.Decision{{By: platforms.Told, Android: true}, {By: platforms.Farm, Android: true}}
	undecided, bySystem := platforms.Decision{}, platforms.Decision{By: platforms.System, Android: true}
	type person struct {
		system string
		d      platforms.Decision
	}
	as081 := []person{{"linux", undecided}, {"linux", bySystem}, {"windows", undecided}, {"windows", bySystem}, {"darwin", androidAlone[0]}, {"darwin", androidAlone[1]}}
	for _, p := range as081 {
		on := iosOn(false, p.system, p.d)
		got := setupText(on, p.system, served, nil, adb, ui.Mode{})
		if low := strings.ToLower(got); got != mcpsetup.Text(p.system, served, nil, adb, ui.Mode{}) || strings.Contains(low, "simulator") || strings.Contains(low, "iphone") || strings.Contains(low, "xcode") {
			t.Errorf("%s, %+v: %s", p.system, p.d, got)
		}
		if instructions(on) != drive.Instructions {
			t.Errorf("%s, %+v: an AI tool is told of iPhones", p.system, p.d)
		}
	}

	for _, d := range []platforms.Decision{undecided, {By: platforms.Told, IOS: true}, {By: platforms.Told, Android: true, IOS: true}} {
		on := iosOn(false, "darwin", d)
		want := strings.Replace(mcpsetup.Text("darwin", served, nil, adb, ui.Mode{}), "on this computer\n", "on this computer\n"+
			"It can use an iPhone or an iOS simulator too. For those, install Xcode from the\nApp Store first and open it once.\n", 1)
		if got := setupText(on, "darwin", served, nil, adb, ui.Mode{}); got != want {
			t.Errorf("on a Mac without Xcode, %+v:\n%s", d, got)
		}
		// The AI tool is told too: with Android's words alone, "what is on my iPhone's screen?" was answered with how to install adb.
		if instructions(on) != simulator.Instructions {
			t.Errorf("%+v: an AI tool on a Mac without Xcode is not told of iPhones", d)
		}
	}
	for _, d := range append(androidAlone, undecided) { // as in 0.10.0: with Xcode, all of it is said whatever was chosen
		if instructions(iosOn(true, "darwin", d)) != simulator.Instructions {
			t.Errorf("with Xcode, %+v: an AI tool is not told of iPhones", d)
		}
	}

	was := mcpsetup.Text("darwin", served, []string{"~/.cursor/mcp.json"}, "Install adb first.", ui.Mode{})
	want := strings.Replace(was, "Let your AI tool use the Android phone on this computer\n", "Let your AI tool use the phone or simulator on this computer\n", 1)
	want = strings.Replace(want, "Then ask your AI tool:", "On an iOS simulator, the first use puts a small helper app on it. Closing your AI tool removes it.\n"+
		"A real iPhone needs that app first. Connect it and run: "+command.Line("setup-ios")+"\n"+
		"Use a test account on both: Apple's own log can keep a password that is typed.\nThen ask your AI tool:", 1)
	if got := setupText(iosOn(true, "darwin", undecided), "darwin", served, []string{"~/.cursor/mcp.json"}, "Install adb first.", ui.Mode{}); got != want || got == was {
		t.Errorf("on a Mac with Xcode:\n%s", got)
	}
}

// Which phones the Mac is for is read as doctor reads it: what a person chose, and then what their workspace tests. mcp asks no question of its own.
func TestMcpKnowsWhichPhonesTheMacIsFor(t *testing.T) {
	folder, before := t.TempDir(), choiceIn
	choiceIn = func() (string, error) { return folder, nil }
	t.Cleanup(func() { choiceIn = before })
	says := func() iosFor { return iosOn(false, "darwin", settledPlatforms(true)) }
	if says() != iosNeedsXcode {
		t.Error("nobody said anything, and the Mac does not hear of iPhones")
	}
	if err := state.KeepWorkspace(folder, []inventory.Platform{inventory.Android}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if says() != iosUnsaid {
		t.Error("the workspace tests Android phones alone, and the Mac hears of iPhones")
	}
	if err := state.SavePlatforms(folder, "iphone"); err != nil {
		t.Fatal(err)
	}
	if says() != iosNeedsXcode {
		t.Error("a person chose iPhones, and the workspace's word stands above theirs")
	}
}
