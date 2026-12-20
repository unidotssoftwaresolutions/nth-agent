package teststeps

import (
	"slices"
	"strings"
	"testing"
)

// ── A BUTTON BY ITS ROW ──────────────────────────────────────────────────────────────────────────────────────────────
//
// An element named like others is found by the text of its row (internal/screen, anchor.go). The scrolls before a step on it become one, until
// that text shows: the text has an address of its own that a run reads off the page, and the element shows when its row does. One found only
// by its place among the others has no scroll until it, and its step says it is found by its place.

// byRow is a tap on the Add of a tray, found by the tray's text.
func byRow(tray string) func(*entry) {
	return func(e *entry) {
		e.Step.Selector, e.Step.Instruction = `xpath=//*[@label="`+tray+`"]/..//*[@name="Add"]`, "Tap the Add button of "+tray
		e.Step.Anchor, e.Step.AnchorSelector = tray, "accessibility-id="+tray
	}
}

// byPlace is a tap on an Add found only by its place among the screen's Adds.
func byPlace(e *entry) {
	e.Step.Selector, e.Step.Instruction, e.Step.Unique, e.Step.ByPlace = "classchain=**/*[`name == \"Add\"`][3]", "Tap the Add button", false, true
}

func TestAScrollUntilAnElementFoundByItsRowScrollsUntilItsRowShows(t *testing.T) {
	for _, c := range []struct {
		rule    string
		session []entry
		steps   []string
		placed  []bool
	}{
		{"two scrolls, then the Add of Tray 22",
			[]entry{opens(shop), scrolls("up", "a"), scrolls("up", "a"), taps("Add", byRow("Tray 22"))},
			[]string{"[2 3] scroll <accessibility-id=Tray 22> <down> <resource-id=a> Scroll down the list until Tray 22 shows",
				`[4] tap <xpath=//*[@label="Tray 22"]/..//*[@name="Add"]> Tap the Add button of Tray 22`}, []bool{false, false}},
		{"one found by its place: the scrolls stay, and its step says it",
			[]entry{opens(shop), scrolls("up", "a"), scrolls("up", "a"), taps("Add", byPlace)},
			[]string{"[2] scroll <down> <resource-id=a> Scroll down the list", "[3] scroll <down> <resource-id=a> Scroll down the list",
				"[4] tap <classchain=**/*[`name == \"Add\"`][3]> Tap the Add button"}, []bool{false, false, true}},
		{"the AI tool's words taken: made again, with its row",
			[]entry{opens(shop), scrolls("up", "a"), scrolls("up", "a"), taps("Add", byRow("Tray 22"), said("press it"))},
			[]string{"[2 3] scroll <accessibility-id=Tray 22> <down> <resource-id=a> Scroll down the list until Tray 22 shows",
				`[4] tap <xpath=//*[@label="Tray 22"]/..//*[@name="Add"]> Tap the Add button of Tray 22`}, []bool{false, false}},
		{"and on Android, by its parent",
			[]entry{opens(shop), taps("Add", func(e *entry) {
				e.Step.Selector = `uiautomator=new UiSelector().text("Tray 22").fromParent(new UiSelector().text("Add"))`
				e.Step.Anchor, e.Step.AnchorSelector = "Tray 22", "text=Tray 22"
			}, said("press it"))},
			[]string{`[2] tap <uiautomator=new UiSelector().text("Tray 22").fromParent(new UiSelector().text("Add"))> Tap the Add button of Tray 22`}, []bool{false}},
		{"a record of 0.8.1, which knows of neither, is as it was",
			[]entry{opens(shop), scrolls("up", "a"), scrolls("up", "a"), taps("Add", counted)},
			[]string{"[2] scroll <down> <resource-id=a> Scroll down the list", "[3] scroll <down> <resource-id=a> Scroll down the list",
				"[4] tap <accessibility-id=Add> Tap the Add button"}, []bool{false, false, false}},
	} {
		got := Of(c.session, 0, 0)
		var steps []string
		var placed []bool
		for _, s := range got.Steps {
			steps, placed = append(steps, line(s)), append(placed, s.ByPlace)
		}
		if !slices.Equal(steps, c.steps) || !slices.Equal(placed, c.placed) {
			t.Errorf("%s:\n  %s %v\nwant\n  %s %v", c.rule, strings.Join(steps, "\n  "), placed, strings.Join(c.steps, "\n  "), c.placed)
		}
	}
}
