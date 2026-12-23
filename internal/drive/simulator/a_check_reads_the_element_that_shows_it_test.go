package simulator

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── A CHECK READS THE ELEMENT THAT SHOWS IT, on a simulator and on an iPhone ─────────────────────────────────────────
//
// Apple gives a label's own words as its name when nobody named it, so a name can be the very value that is checked: it is then no address. The
// rest is as on Android (internal/drive, the test of the same name).

func around(kind, more, inside string) string {
	return `<XCUIElementType` + kind + ` type="XCUIElementType` + kind + `" enabled="true" ` + more + `>` + inside + `</XCUIElementType` + kind + `>`
}

func label(name, text, at string) string {
	return one("StaticText", `name="`+name+`" label="`+text+`" value="`+text+`" `+at)
}

// basketOf is the shop's basket: a button, and what it shows.
func basketOf(shows ...string) string {
	return page(shop, one("Button", `name="Add to basket" label="Add to basket" traits="Button" x="16" y="700" width="370" height="50"`)+strings.Join(shows, ""))
}

func row(name, amount, y string) string {
	return around("Other", `x="16" y="`+y+`" width="370" height="20"`,
		label(name, name, `x="16" y="`+y+`" width="100" height="20"`)+label(amount, amount, `x="300" y="`+y+`" width="86" height="20"`))
}

var baskets = []struct{ what, page, shows, want string }{
	{"a total with an identifier", basketOf(row("Items", "$20.00", "200"), label("total_amount", "$28.00", `x="300" y="300" width="86" height="20"`)), "$28.00",
		"accessibility-id=total_amount"},
	{"a total with no identifier beside its name", basketOf(row("Items", "$20.00", "200"), row("Total", "$28.00", "300")), "$28.00",
		`xpath=//*[@label="Total"]/following-sibling::*[1]`},
	{"$28.00 beside $128.00", basketOf(row("Before", "$128.00", "200"), row("Total", "$28.00", "300")), "$28.00", `xpath=//*[@label="Total"]/following-sibling::*[1]`},
	{"a name that is the value, and nothing beside it", basketOf(label("$28.00", "$28.00", `x="300" y="300" width="86" height="20"`)), "$28.00", ""},
	{"a web page", basketOf(around("WebView", `x="0" y="100" width="402" height="500"`, row("Total", "$28.00", "300"))), "$28.00", ""},
	{"a text with a word, as before", basketOf(label("Added: Tray 12", "Added: Tray 12", `x="16" y="300" width="200" height="20"`)), "Added: Tray 12", ""},
}

// saysOne saves with one check and holds what was sent with it.
func saysOne(t *testing.T, ai *talk, saves *savedHere, shows, want string) {
	t.Helper()
	before := len(saves.sent)
	said, failed := ai.call("save_test", map[string]any{"name": "The basket", "checks": []any{map[string]any{"shows": shows}}})
	if failed || len(saves.sent) != before+1 {
		t.Fatalf("save_test says %s", said)
	}
	if got := saves.sent[before].Checks; len(got) != 1 || got[0] != (teststeps.Check{After: 1, Shows: shows, Selector: want}) {
		t.Errorf("%s is sent as %+v, want %s", shows, got, want)
	}
}

func TestACheckOnANumberNamesItsElementOnASimulator(t *testing.T) {
	for _, c := range baskets {
		timed(t, c.what, func(t *testing.T) {
			mac := newMac(t)
			ai, saves := at(t, mac), &savedHere{}
			ai.desk.Account = saves
			mac.opens = basketOf()
			ai.call("open_app", map[string]any{"app": shop})
			list, _ := ai.call("elements", nil)
			mac.mu.Lock()
			mac.next = c.page
			mac.mu.Unlock()
			if said, failed := ai.call("tap", map[string]any{"id": ai.idOf(list, "Add to basket", 1)}); failed {
				t.Fatal(said)
			}
			saysOne(t, ai, saves, c.shows, c.want)
			if strings.Contains(c.what, "with") && !strings.Contains(c.what, "word") {
				ai.is("save_test", map[string]any{"name": "x", "checks": []any{map[string]any{"shows": "$99.00"}}}, `"$99.00" was not on the screen after step 3, so nothing was sent. `+
					`Give shows as elements tells it, or give after, the step it came after. If only the picture shows it, or it should be there and is not, say it in words as check.`)
			}
		})
	}
}

func TestACheckOnANumberNamesItsElementOnAnIPhone(t *testing.T) {
	for _, c := range baskets {
		timed(t, c.what, func(t *testing.T) {
			p := adas(t)
			p.opens = basketOf()
			ai, saves := withPhones(t, p), &savedHere{}
			ai.desk.Account = saves
			ai.call("open_app", map[string]any{"app": shop})
			list, _ := ai.call("elements", nil)
			p.change(func() { p.aMac.next = c.page })
			if said, failed := ai.call("tap", map[string]any{"id": ai.idOf(list, "Add to basket", 1)}); failed {
				t.Fatal(said)
			}
			saysOne(t, ai, saves, c.shows, c.want)
		})
	}
}

// THE SHOP'S OWN LIST, as a simulator gave it: a number that is on it many times is asked about, each by its row.
func TestANumberTheShopsListHoldsTwiceIsAskedAbout(t *testing.T) {
	timed(t, "", func(t *testing.T) {
		mac := newMac(t)
		ai, saves := at(t, mac), &savedHere{}
		ai.desk.Account = saves
		mac.opens = basketOf()
		ai.call("open_app", map[string]any{"app": shop})
		list, _ := ai.call("elements", nil)
		mac.mu.Lock()
		mac.next = basketOf(row("Subtotal", "$28.00", "200"), row("Total", "$28.00", "300"))
		mac.mu.Unlock()
		ai.call("tap", map[string]any{"id": ai.idOf(list, "Add to basket", 1)})
		said, failed := ai.call("save_test", map[string]any{"name": "x", "checks": []any{map[string]any{"shows": "$28.00"}}})
		if !failed || len(saves.sent) != 0 || !strings.Contains(said, `beside "Subtotal"`) || !strings.Contains(said, `beside "Total"`) {
			t.Fatalf("save_test says %s", said)
		}
		id := ai.idOf(said, `beside "Total"`, 1)
		if said, failed := ai.call("save_test", map[string]any{"name": "x", "checks": []any{map[string]any{"shows": "$28.00", "id": id}}}); failed {
			t.Fatal(said)
		}
		if got := saves.sent[0].Checks[0].Selector; got != `xpath=//*[@label="Total"]/following-sibling::*[1]` {
			t.Errorf("reads %s", got)
		}
	})
}
