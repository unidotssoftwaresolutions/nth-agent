package drive

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// ── WHAT IS SAVED OF A SCREEN WAS SHOWN FIRST ────────────────────────────────────────────────────────────────────────

// pressedOnce opens the shop, taps the one button of a screen, and links the computer: steps 1 and 3.
func pressedOnce(t *testing.T, button string) *saver {
	t.Helper()
	v := saves(t)
	v.p.Be(func() { v.p.Shown, v.p.Next = button, shownText("", "Opened", "[0,400][1080,900]") })
	v.call(t, "open_app", map[string]any{"app": fakephone.Shop})
	if a := v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), " button ")}); a.Failed {
		t.Fatal(words(a))
	}
	return v
}

// A LONG TEXT IS NOT SAVED: the step says how it begins, and nothing more of it leaves the computer.
func TestOfALongTextOnlyWhatTheStepShowsIsSaved(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		var message []string
		for i := range 60 {
			message = append(message, "word"+string(rune('A'+i/26))+string(rune('a'+i%26)))
		}
		v := pressedOnce(t, fakephone.Node(aPress, "", strings.Join(message, " "), "", `clickable="true"`, "[0,400][1080,900]", ""))
		shown := words(v.call(t, "test_steps", nil))
		if !strings.Contains(shown, "1 step") || !strings.Contains(shown, message[0]) {
			t.Fatalf("test_steps says:\n%s", shown)
		}
		v.connected(t)
		if a := v.call(t, "save_test", map[string]any{"name": "x"}); a.Failed {
			t.Fatal(words(a))
		}
		requests := v.s.Requests(door)
		body := requests[len(requests)-1].Body
		if !strings.Contains(body, message[0]) {
			t.Fatalf("no step was sent: %s", body)
		}
		for _, word := range message {
			if strings.Contains(body, word) && !strings.Contains(shown, word) {
				t.Errorf("%s was sent, and test_steps had not shown it", word)
			}
		}
	})
}

// A TEXT AN ADDRESS HOLDS AND THE STEP'S SENTENCE DOES NOT, or not whole, is told under the steps.
func TestTestStepsTellsATextItsSentenceDoesNotShow(t *testing.T) {
	for _, c := range []struct{ what, text, desc, says string }{
		{"a name the sentence cuts", "Deliver my order to the neighbour on the second floor, please", "",
			`Found by a text that is not whole in the words above, and is saved with the test: step 3 by "Deliver my order to the neighbour on the second floor, please".`},
		{"a short text beside a description too long for a name", "Pay", strings.Repeat("what happens then ", 5),
			`Found by a text that is not whole in the words above, and is saved with the test: step 3 by "Pay".`},
		{"a name the sentence shows", "Pay", "", ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				v := pressedOnce(t, fakephone.Node(aPress, "", c.text, c.desc, `clickable="true"`, "[0,400][1080,900]", ""))
				said := words(v.call(t, "test_steps", nil))
				if c.says == "" && strings.Contains(said, "Found by") || !strings.Contains(said, c.says) {
					t.Errorf("test_steps says:\n%s\nwant in it\n%s", said, c.says)
				}
			})
		})
	}
}

// A CHECK ON A NUMBER is told of where such a check would carry a text of the screen, and only there.
func TestTestStepsTellsThatACheckMayCarryATextNearIt(t *testing.T) {
	for _, c := range []struct {
		what, screen string
		says         bool
	}{
		{"a price beside its name", basket(line("Total", "$28.00", "400", "500")), true},
		{"a price with an id", basket(shownText("total", "$28.00", "[60,400][1020,500]")), false},
		{"no number", basket(shownText("", "Thank you", "[60,400][1020,500]")), false},
	} {
		t.Run(c.what, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				v := bought(t, c.screen)
				if said := words(v.call(t, "test_steps", nil)); strings.HasSuffix(said, "\n"+numberByText) != c.says {
					t.Errorf("test_steps says:\n%s", said)
				}
			})
		})
	}
}
