package drive

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── A CHECK READS THE ELEMENT THAT SHOWS IT ──────────────────────────────────────────────────────────────────────────
//
// "Check that the total is $28.00" was sent as a bare text. NthCase looks for a text on the whole screen only when it holds a word, since a number
// is there by accident too, so no such check was ever made and the test passed whatever the total was. The agent read the screen: it knows which
// element showed the text, and sends that element's address with the check. The AI tool is asked only when several show it.

const (
	aText  = "android.widget.TextView"
	aBox   = "android.widget.LinearLayout"
	aPress = "android.widget.Button"
	shopID = fakephone.Shop + ":id/"
)

func shownText(id, text, at string) string {
	if id != "" {
		id = shopID + id
	}
	return fakephone.Node(aText, id, text, "", "", at, "")
}

// basket is a screen with a button to press and what else it shows.
func basket(shows ...string) string {
	return fakephone.Node("android.widget.FrameLayout", "", "", "", "", "[0,0][1080,2400]",
		fakephone.Node(aPress, shopID+"add", "Add to basket", "", `clickable="true"`, "[60,2000][1020,2140]", "")+strings.Join(shows, ""))
}

// line is a row that shows a name and an amount, neither with an id.
func line(name, amount, top, bottom string) string {
	return fakephone.Node(aBox, "", "", "", "", "[60,"+top+"][1020,"+bottom+"]",
		shownText("", name, "[60,"+top+"][400,"+bottom+"]")+shownText("", amount, "[800,"+top+"][1020,"+bottom+"]"))
}

// bought opens the shop on an empty basket and taps once: step 3, after which the screen is then. It is linked, so a save goes to the door.
func bought(t *testing.T, then string) *saver {
	t.Helper()
	v := saves(t)
	v.p.Be(func() { v.p.Shown, v.p.Next = basket(), then })
	v.call(t, "open_app", map[string]any{"app": fakephone.Shop}) // 1
	v.tapsAdd(t)                                                 // 3
	v.elements(t)
	v.connected(t)
	return v
}

func (v *saver) tapsAdd(t *testing.T) {
	t.Helper()
	if a := v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), "Add to basket")}); a.Failed {
		t.Fatal(words(a))
	}
}

func checking(checks ...map[string]any) map[string]any {
	list := make([]any, len(checks))
	for i, c := range checks {
		list[i] = c
	}
	return map[string]any{"name": "The basket", "checks": list}
}

// sent is the checks of the last save that reached the door.
func (v *saver) sent(t *testing.T) []map[string]any {
	t.Helper()
	requests := v.s.Requests(door)
	for i := len(requests) - 1; i >= 0; i-- {
		if requests[i].Body == "" {
			continue
		}
		var one struct{ Checks []map[string]any }
		if err := json.Unmarshal([]byte(requests[i].Body), &one); err != nil {
			t.Fatal(err)
		}
		return one.Checks
	}
	t.Fatal("no save was sent")
	return nil
}

// names saves, and holds the address that was sent with the one check, "" for none.
func (v *saver) names(t *testing.T, check map[string]any, want string) {
	t.Helper()
	if a := v.call(t, "save_test", checking(check)); a.Failed {
		t.Errorf("%v: %s", check, words(a))
		return
	}
	sent := v.sent(t)
	if len(sent) != 1 || sent[0]["shows"] != check["shows"] {
		t.Fatalf("%v is sent as %v", check, sent)
	}
	if got, there := sent[0]["selector"]; (want == "") == there || (there && got != want) {
		t.Errorf("%v reads %v, want %q", check, got, want)
	}
	if len(sent[0]) > 3 || sent[0]["id"] != nil {
		t.Errorf("more is sent than a check: %v", sent[0])
	}
}

// refusedUnsent holds a refusal, and that nothing left the computer for it.
func (v *saver) refusedUnsent(t *testing.T, args map[string]any, want string) {
	t.Helper()
	before := len(v.s.Requests(""))
	v.says(t, args, true, want)
	if after := len(v.s.Requests("")); after != before {
		t.Errorf("%d requests were sent for what is refused here", after-before)
	}
}

func TestACheckOnANumberNamesItsElement(t *testing.T) {
	for _, c := range []struct {
		what, screen, shows, want string
	}{
		{"a total with an id", basket(line("Items", "$20.00", "300", "360"), shownText("total_amount", "$28.00", "[800,500][1020,560]")), "$28.00",
			"resource-id=" + shopID + "total_amount"},
		{"a total with no id beside its name", basket(line("Items", "$20.00", "300", "360"), line("Total", "$28.00", "500", "560")), "$28.00",
			`xpath=//*[@text="Total"]/following-sibling::*[1]`},
		{"$28.00 beside $128.00", basket(line("Before", "$128.00", "300", "360"), line("Total", "$28.00", "500", "560")), "$28.00",
			`xpath=//*[@text="Total"]/following-sibling::*[1]`},
		{"inside a longer text", basket(line("Before", "Was $128.00", "300", "360"), shownText("sum", "Sum: $28.00", "[60,500][1020,560]")), "$28.00",
			"resource-id=" + shopID + "sum"},
		{"a count", basket(line("In your basket", "3", "300", "360"), line("Total", "$13.00", "500", "560")), "3",
			`xpath=//*[@text="In your basket"]/following-sibling::*[1]`},
		{"nothing to find it by but itself", basket(shownText("", "$28.00", "[800,500][1020,560]")), "$28.00", ""},
		{"an id that is the value", basket(shownText("28.00", "$28.00", "[800,500][1020,560]")), "$28.00", ""},
		{"a text with a word, as before", basket(shownText("note", "Your basket is empty", "[60,500][1020,560]")), "Your basket is empty", ""},
		{"a text with a word that is on no screen, as before", basket(line("Total", "$28.00", "500", "560")), "Thank you", ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) { bought(t, c.screen).names(t, map[string]any{"shows": c.shows}, c.want) })
		})
	}
}

// THE LATEST READING BEFORE THE NEXT ACTION COUNTS: a total may come a moment after the tap.
func TestATextThatCameLaterCounts(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "…", "500", "560")))
		v.p.Be(func() { v.p.Shown = basket(line("Total", "$28.00", "500", "560")) })
		v.elements(t)
		v.names(t, map[string]any{"shows": "$28.00"}, `xpath=//*[@text="Total"]/following-sibling::*[1]`)
	})
}

// A check after a step that is not the last reads that step's screen, not the last one's.
func TestACheckReadsItsOwnStepsScreen(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$28.00", "500", "560")))
		v.p.Be(func() { v.p.Next = basket(shownText("paid", "$31.00", "[800,500][1020,560]")) })
		v.tapsAdd(t) // 6
		v.elements(t)
		v.names(t, map[string]any{"after": 3.0, "shows": "$28.00"}, `xpath=//*[@text="Total"]/following-sibling::*[1]`)
		v.names(t, map[string]any{"after": 6.0, "shows": "$31.00"}, "resource-id="+shopID+"paid")
		v.refusedUnsent(t, checking(map[string]any{"after": 3.0, "shows": "$31.00"}), notShown("$31.00", 3))
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00"}), notShown("$28.00", 6))
	})
}

// A call that was refused before it touched anything leaves the step's screen as it was, and so does a tap that changed nothing.
func TestWhatTouchedNothingEndsNoScreen(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "…", "500", "560")))
		if a := v.call(t, "tap", map[string]any{"id": "zz9"}); !a.Failed {
			t.Fatal(words(a))
		}
		v.tapsAdd(t) // changes nothing: no step
		v.p.Be(func() { v.p.Shown = basket(line("Total", "$28.00", "500", "560")) })
		v.elements(t)
		v.names(t, map[string]any{"shows": "$28.00"}, `xpath=//*[@text="Total"]/following-sibling::*[1]`)
	})
}

// A QUESTION FOR A PERMISSION is not asked in a run, so what the app showed after the answer is what the step before it led to.
func TestAnAnswerToAPermissionEndsNoScreen(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$56.00", "500", "560")))
		v.p.Be(func() { v.p.Shown, v.p.Screen = "", "permission" })
		v.call(t, "tap", map[string]any{"id": idOf(t, v.elements(t), "While using the app")})
		v.p.Be(func() { v.p.Screen, v.p.Shown = "feed", basket(line("Total", "$28.00", "500", "560")) })
		v.elements(t)
		v.names(t, map[string]any{"shows": "$28.00"}, `xpath=//*[@text="Total"]/following-sibling::*[1]`)
	})
}

// WHAT WAS DONE SINCE ENDS A STEP'S SCREEN, also what is no step: another app that was opened, or one that was stopped.
func TestWhatWasDoneSinceEndsAScreen(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$56.00", "500", "560")))
		v.call(t, "stop_app", map[string]any{"app": fakephone.Shop})
		v.p.Be(func() { v.p.Shown = basket(line("Total", "$28.00", "500", "560")) })
		v.elements(t)
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00"}), notShown("$28.00", 3))
	})
}

// Only so many screens are kept, the newest, and nothing is said of one that is gone.
func TestOnlySoManyScreensAreKept(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$28.00", "500", "560")))
		look := &Look{Tree: v.saw[3].tree}
		for range 3 * readingsKept {
			v.done = append(v.done, v.done[2])
			v.acted(phoneID, look)
		}
		kept := 0
		for _, r := range v.saw {
			if r.tree != nil {
				kept++
			}
		}
		if kept != readingsKept || v.saw[3].tree != nil || v.saw[len(v.done)].tree == nil {
			t.Errorf("%d screens are kept", kept)
		}
	})
}

func notShown(text string, step int) string {
	return `"` + text + `" was not on the screen after step ` + string(rune('0'+step)) + `, so nothing was sent. Give shows as elements tells it, or give after, the step it came after. ` +
		`If only the picture shows it, or it should be there and is not, say it in words as check.`
}

func TestATextTheScreenNeverShowedIsNotSent(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$128.00", "500", "560")))
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00"}), notShown("$28.00", 3))
		// In words it goes as it did.
		if a := v.call(t, "save_test", checking(map[string]any{"check": "the total is $28.00"})); a.Failed || v.sent(t)[0]["selector"] != nil {
			t.Errorf("%s %v", words(a), v.sent(t))
		}
	})
}

// SEVERAL SHOW IT: the AI tool is told which, and says one by the id it was given there.
func TestTheSameAmountTwiceIsAskedAbout(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Subtotal", "$28.00", "300", "360"), line("Total", "$28.00", "500", "560")))
		const which = `"$28.00" is on the screen more than once after step 3, so nothing was sent. Say which one is meant with its id on that check:
%1 text "$28.00" 341,128,435,154, beside "Subtotal"
%2 text "$28.00" 341,213,435,239, beside "Total"`
		asked := func(letter string) string { return strings.ReplaceAll(which, "%", letter) }
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00"}), asked("c"))
		v.names(t, map[string]any{"shows": "$28.00", "id": "c2"}, `xpath=//*[@text="Total"]/following-sibling::*[1]`)
		v.names(t, map[string]any{"shows": "$28.00", "id": "c1"}, `xpath=//*[@text="Subtotal"]/following-sibling::*[1]`)
		// An id of another list says nothing here, and neither does one of this list once the screen was read as another.
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00", "id": "b1"}), asked("d"))
		v.p.Be(func() {
			v.p.Shown = basket(line("Subtotal", "$28.00", "300", "360"), line("Shipping", "$0.00", "400", "460"), line("Total", "$28.00", "500", "560"))
		})
		v.elements(t) // e
		v.refusedUnsent(t, checking(map[string]any{"shows": "$28.00", "id": "c2"}), asked("f"))
	})
}

// A WEB PAGE has no address a run could use, and the door says that the check was not made. The agent adds nothing.
func TestANumberInAWebPageIsSentAsBefore(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(fakephone.Node("android.webkit.WebView", "", "Checkout", "", "", "[0,300][1080,1900]", line("Total", "$28.00", "500", "560"))))
		v.names(t, map[string]any{"shows": "$28.00"}, "")
		v.names(t, map[string]any{"shows": "$99.00"}, "") // what a page shows may not all be told
		if said := v.said.String(); !strings.Contains(said, `The check for \"$28.00\" was not made: a number or a short word can show up anywhere on a screen.`) {
			t.Errorf("the door's sentence is not passed on:\n%s", said)
		}
	})
}

// NO SUCH SCREEN WAS READ: nobody looked after the last tap, and the check goes as it did.
func TestAScreenThatWasNotReadSendsNoAddress(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$28.00", "500", "560")))
		v.p.Be(func() { v.p.Next = basket(line("Total", "$56.00", "500", "560")) })
		v.tapsAdd(t)
		v.names(t, map[string]any{"shows": "$56.00"}, "")
	})
}

// A SECRET NEVER STANDS IN THE ADDRESS, by the rule for a step's: an id or a text that holds one is no way to the element.
func TestNoSecretIsInACheck(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		v := saves(t)
		v.p.Be(func() {
			v.p.Shown = basket(fakephone.Node("android.widget.EditText", shopID+"code", "", "", `clickable="true" focused="true"`, "[60,800][1020,900]", ""))
			v.p.Next = v.p.Shown
		})
		v.call(t, "open_app", map[string]any{"app": fakephone.Shop})
		v.tapsAdd(t)
		v.call(t, "type", map[string]any{"text": "tango77", "secret": true})
		v.p.Be(func() {
			v.p.Next = basket(shownText("", "Total", "[60,500][400,560]"), shownText("", "Code tango77", "[500,500][700,560]"), shownText("tango77_sum", "$28.00", "[800,500][1020,560]"))
			v.p.Shown = basket()
		})
		v.tapsAdd(t)
		n := float64(len(v.done))
		v.elements(t)
		v.connected(t)
		a := v.call(t, "save_test", map[string]any{"name": "x", "from": n, "checks": []any{map[string]any{"shows": "$28.00"}}})
		if sent := v.sent(t); a.Failed || sent[0]["selector"] != `xpath=//*[@text="Total"]/following-sibling::*[2]` {
			t.Errorf("%s %v", words(a), sent)
		}
		for _, r := range v.s.Requests("") {
			if strings.Contains(r.Body, "tango77") {
				t.Errorf("sent %s", r.Body)
			}
		}
	})
}

// WHAT IS SENT WHERE NO CHECK IS ABOUT A NUMBER is, to the byte, what 0.10.2 sent; and the session's log is the same with a number too.
func TestWithoutANumberTheSaveIsAsItWas(t *testing.T) {
	b, err := json.Marshal(teststeps.Save{PackageID: "p", Platform: "Android", Name: "n", Steps: []teststeps.Saved{},
		Checks: []teststeps.Check{{After: 1, Shows: "Welcome"}, {After: 2, Check: "it is right"}}})
	if want := `{"packageId":"p","platform":"Android","name":"n","steps":[],"checks":[{"after":1,"shows":"Welcome"},{"after":2,"check":"it is right"}]}`; err != nil || string(b) != want {
		t.Errorf("%s\nwant %s", b, want)
	}
	inThePhonesTime(t, func(t *testing.T) {
		v := bought(t, basket(line("Total", "$28.00", "500", "560")))
		if a := v.call(t, "save_test", checking(map[string]any{"shows": " Total "}, map[string]any{"after": 3.0, "check": "it costs $28.00"})); a.Failed {
			t.Fatal(words(a))
		}
		requests := v.s.Requests(door)
		body := ""
		for _, r := range requests {
			if r.Body != "" {
				body = r.Body
			}
		}
		if want := `"checks":[{"after":1,"shows":" Total "},{"after":1,"check":"it costs $28.00"}]}`; !strings.HasSuffix(body, want) {
			t.Errorf("sent %s\nwant it to end %s", body, want)
		}
	})
}
