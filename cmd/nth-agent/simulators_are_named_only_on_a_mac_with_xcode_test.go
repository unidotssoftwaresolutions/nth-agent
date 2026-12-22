package main

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// A person without Xcode reads 0.8.1's words, whatever their computer is: the records of 0.8.1 hold them (internal/drive). One with it reads
// a title that names both, and one line more.
func TestSimulatorsAreNamedOnlyOnAMacWithXcode(t *testing.T) {
	served := []string{"npx", "-y", "nthcase-agent@latest", "mcp"}
	for _, system := range []string{"darwin", "linux", "windows"} {
		if got := setupText(false, system, served, nil, "", ui.Mode{}); got != mcpsetup.Text(system, served, nil, "", ui.Mode{}) || strings.Contains(strings.ToLower(got), "simulator") {
			t.Errorf("%s: %s", system, got)
		}
	}
	if instructions(false) != drive.Instructions || instructions(true) != simulator.Instructions {
		t.Error("what an AI tool is told does not go by whether there is an Xcode")
	}

	was := mcpsetup.Text("darwin", served, []string{"~/.cursor/mcp.json"}, "Install adb first.", ui.Mode{})
	want := strings.Replace(was, "Let your AI tool use the Android phone on this computer\n", "Let your AI tool use the phone or simulator on this computer\n", 1)
	want = strings.Replace(want, "Then ask your AI tool:", "On an iOS simulator, the first use puts a small helper app on it. Closing your AI tool removes it.\n"+
		"A real iPhone needs that app first. Connect it and run: "+command.Line("setup-ios")+"\n"+
		"Use a test account on both: Apple's own log can keep a password that is typed.\nThen ask your AI tool:", 1)
	if got := setupText(true, "darwin", served, []string{"~/.cursor/mcp.json"}, "Install adb first.", ui.Mode{}); got != want || got == was {
		t.Errorf("on a Mac with Xcode:\n%s", got)
	}
}
