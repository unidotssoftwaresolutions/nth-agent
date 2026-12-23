package account

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// The door takes the address of the element that shows a check's text, and says which checks it did not make. The stand-in answers with the real
// door's own sentences, which are in its door.json.
func TestTheDoorTakesTheElementOfACheck(t *testing.T) {
	const page = "https://nthcase.com/scenarios/22222222-2222-4222-8222-222222222222"
	const why = "a number or a short word can show up anywhere on a screen."
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	n := 0
	with := func(checks ...teststeps.Check) teststeps.Save {
		n++
		test := aTest(fmt.Sprint("t", n))
		test.Checks = checks
		return test
	}
	price := teststeps.Check{After: 2, Shows: "$28.00"}
	a.says(with(price), `Connected to Acme. Saved "t1": 2 steps. It checks nothing yet, so a run shows only that the app did not crash. The check for "$28.00" was not made: `+why+
		` To check it, name the element that shows it, or give a longer text. Open it: `+page)
	a.says(with(teststeps.Check{After: 1, Shows: "17"}, price, teststeps.Check{After: 2, Check: "it is right"}), `Saved in Acme: "t2", 2 steps, 1 check. The checks for "17" and "$28.00" were not made: `+why+
		` To check them, name the element that shows each one, or give longer texts. Open it to run it: `+page)
	price.Selector = "accessibility-id=cart_total"
	a.says(with(price), `Saved in Acme: "t3", 2 steps, 1 check. Open it to run it: `+page)
	sent := s.Requests("/api/agent/saved-sessions")
	if body := sent[len(sent)-1].Body; !strings.HasSuffix(body, `"checks":[{"after":2,"shows":"$28.00","selector":"accessibility-id=cart_total"}]}`) {
		t.Errorf("sent %s", body)
	}

	long := price
	long.Selector = strings.Repeat("x", 12400)
	size := 0
	for _, words := range []string{aTest("").Steps[1].Instruction, aTest("").Steps[1].Value, aTest("").Steps[1].Selector, long.Shows, long.Selector} {
		size += len(words)
	}
	for _, c := range []struct {
		check teststeps.Check
		says  string
	}{
		{teststeps.Check{After: 2, Check: "it is right", Selector: "text=x"}, "A check in words can't name an element. Send the element with the exact text it shows, or leave it out."},
		{teststeps.Check{After: 2, Selector: "text=x"}, "A check needs the exact text the screen shows, or words saying what to check."},
		{teststeps.Check{After: 2, Shows: "1", Selector: `text=see HTTPS://example.com`}, "A check can't name a web address. The NthCase agent saves what was done on the phone's screen."},
		{teststeps.Check{After: 2, Shows: "1", Selector: `text=www.example.com`}, "A check can't name a web address. The NthCase agent saves what was done on the phone's screen."},
		{teststeps.Check{After: 2, Shows: "1", Selector: `text={{ Secret:Login.password}}`},
			"A check has a {{…}} reference that is not one of the app's saved logins. Use plain text, or name a saved login in a step that types."},
		{long, fmt.Sprintf("Step 2 has 12,%03d characters; a step may have at most 12,000 characters (its instruction, expected result, value, selectors and context together). "+
			"Shorten it, or split it into more steps.", size-12000)},
	} {
		a.refuses(with(c.check), c.says)
		if !strings.HasPrefix(c.says, "Step 2") && !slices.ContainsFunc(standin.Door(), func(one standin.Said) bool { return one.Says == c.says }) {
			t.Errorf("the door's answers do not hold %q", c.says)
		}
	}
}
