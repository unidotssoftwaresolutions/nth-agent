package drive

import (
	"fmt"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// ── AN AI TOOL THAT SAYS WHAT THE AGENT SAYS ─────────────────────────────────────────────────────────────────────────
//
// The same session three times on the stand-in phone: the AI tool says nothing of what each call does, then says the agent's own sentence for
// each word for word, then says other words for each. THE TEST IS THE SAME, word for word, all three times: where its words came from is what
// the log says, never what they are.

func TestAStepsWordsAreTheSameWhateverTheAIToolSays(t *testing.T) {
	inThePhonesTime(t, aStepsWordsAreTheSameWhateverTheAIToolSays)
}

func aStepsWordsAreTheSameWhateverTheAIToolSays(t *testing.T) {
	const want = `
A test of com.example.shop, 8 steps:
    3  Type ada into the Email field
    5  Type a secret into the Password field, then press Enter
 6, 7  Scroll down the list until Item 8 shows
    9  Tap the Item 8 button
   11  Long-press the Item 8 button
   12  Go back
   13  Scroll down the list
Left out: 15, a tap inside a web page; 16, a tap that changed nothing.
Step 5 typed a secret, which is never saved: the test needs a saved login there.
It checks nothing yet. Give save_test a text the screen should show.`
	var own []string    // the agent's own sentence for each call that touched, as the session that said nothing logged it
	var taken [2][]bool // whether the agent took the AI tool's words for it, when it said the agent's own and when it said others
	for _, saying := range []string{"nothing", "the agent's own words", "other words"} {
		p := fakephone.New()
		d, log := desk(t, p)
		look := func() string { return works(t, d, "elements", nil) }
		n := 0
		do := func(tool string, args map[string]any) {
			t.Helper()
			switch saying {
			case "the agent's own words":
				args["step"] = own[n]
			case "other words":
				args["step"] = "do what comes next"
			}
			n++
			works(t, d, tool, args)
			switch s := log.entries[len(log.entries)-1].Step; saying {
			case "nothing":
				own = append(own, s.Instruction)
			case "the agent's own words":
				taken[0] = append(taken[0], s.SaidTaken)
			default:
				taken[1] = append(taken[1], s.SaidTaken)
			}
		}
		do("open_app", map[string]any{"app": fakephone.Shop})                                                       // 1
		do("type", map[string]any{"id": idOf(t, look(), "Email"), "text": "ada"})                                   // 3
		do("type", map[string]any{"id": idOf(t, look(), "password field"), "text": "correct horse", "enter": true}) // 5
		p.Be(func() { p.Screen = "feed" })
		do("scroll", map[string]any{"direction": "down"})                   // 6
		do("scroll", map[string]any{"direction": "down"})                   // 7
		do("tap", map[string]any{"id": idOf(t, look(), `"Item 8"`)})        // 9
		do("long_press", map[string]any{"id": idOf(t, look(), `"Item 8"`)}) // 11
		do("press", map[string]any{"key": "back"})                          // 12
		p.Be(func() { p.Screen = "feed" })
		do("scroll", map[string]any{"direction": "down"}) // 13
		p.Be(func() { p.Screen = "web" })
		do("tap", map[string]any{"id": idOf(t, look(), `"Pay"`)}) // 15
		do("tap", map[string]any{"x": 231.0, "y": 90.0})          // 16
		steps(t, d, nil, want)
		if saying != "the agent's own words" {
			continue
		}
		mine := 0 // the agent's own sentence, which the AI tool said too: the case that read as the AI tool's before
		for _, e := range log.entries {
			if e.Step != nil && e.Step.Said != e.Step.Instruction {
				t.Errorf("the AI tool did not say the agent's sentence: %q and %q", e.Step.Said, e.Step.Instruction)
			}
			if e.Step != nil && !e.Step.SaidTaken {
				mine++
			}
		}
		if mine < 7 {
			t.Errorf("only %d calls kept the agent's own sentence", mine)
		}
	}
	// THE AGENT TAKES THE AI TOOL'S WORDS WHERE IT HAS NONE OF ITS OWN, whatever they are: the three scrolls in a list with no name, and the last
	// tap, on an element named by its id alone.
	if got, want := fmt.Sprint(taken[0]), "[false false false true true false false false true false true]"; got != want || fmt.Sprint(taken[1]) != got {
		t.Errorf("taken when it said the agent's words: %s, other words: %v; want %s", got, taken[1], want)
	}
}
