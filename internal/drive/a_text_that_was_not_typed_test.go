package drive

import (
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

// A TEXT THAT WAS TYPED NOWHERE IS NOT IN THE RECORD. The AI tool may leave `secret` out, and the field the text was meant for may never have been
// read; so a `type` that failed before it touched the phone keeps dots. And a password field is noticed before anything can fail: what the
// call is answered does not quote a character of it either.
func TestATextThatWasTypedNowhereIsNotInTheRecord(t *testing.T) {
	for _, c := range []struct {
		name, field, text string
		then              func(t *testing.T, d *Desk, p *fakephone.Phone)
		quotes            string // what of the text the answer may quote
	}{
		{name: "a letter that cannot be typed, for a password field", field: "password field", text: "correct horse ş"},
		{name: "a letter that cannot be typed, for another field", field: "Email", text: "correct horse ş", quotes: "ş"},
		{name: "a line break", field: "Email", text: "correct horse\n"},
		{name: "the screen is off", field: "password field", text: "correct horse", then: func(_ *testing.T, _ *Desk, p *fakephone.Phone) { p.Be(func() { p.Off = true }) }},
		{name: "an old id", field: "password field", text: "correct horse", then: func(t *testing.T, d *Desk, _ *fakephone.Phone) { works(t, d, "elements", nil) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			inThePhonesTime(t, func(t *testing.T) {
				p := fakephone.New()
				d, log := desk(t, p)
				id := idOf(t, works(t, d, "elements", nil), c.field)
				if c.then != nil {
					c.then(t, d, p)
				}
				said := refuses(t, d, "type", map[string]any{"id": id, "text": c.text, "step": "type " + c.text})
				if len(touched(p)) != 0 {
					t.Fatalf("the phone was touched: %v", touched(p))
				}
				if strings.Contains(said, "horse") || (c.quotes == "" && strings.Contains(said, "ş")) {
					t.Errorf("the answer quotes the text: %s", said)
				}
				last := string(asJSON(t, log.entries[len(log.entries)-1]))
				if strings.Contains(last, "horse") || !strings.Contains(last, `"text":"`+hidden+`"`) {
					t.Errorf("the record holds the text: %s", last)
				}
			})
		})
	}
}

// THE FIELD THAT HAS THE FOCUS IS ENOUGH: with no id, the text is for that one.
func TestATextForTheFocusedPasswordFieldIsASecretBeforeItIsTyped(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, log := desk(t, p)
		works(t, d, "tap", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "password field")})
		if said := refuses(t, d, "type", map[string]any{"text": "tulip ş"}); strings.Contains(said, "ş") {
			t.Errorf("the answer quotes the password: %s", said)
		}
		works(t, d, "type", map[string]any{"text": "tulip seven"})
		for _, e := range log.entries {
			if kept := string(asJSON(t, e)); strings.Contains(kept, "tulip") {
				t.Errorf("the record holds the password: %s", kept)
			}
		}
	})
}

// WHAT WAS TYPED STAYS IN THE RECORD, and a failure after the phone was touched says what may stand there now.
func TestATextThatWasTypedStaysInTheRecord(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		p := fakephone.New()
		d, log := desk(t, p)
		works(t, d, "type", map[string]any{"id": idOf(t, works(t, d, "elements", nil), "Email"), "text": "ada@example.org"})
		if last := string(asJSON(t, log.entries[len(log.entries)-1])); !strings.Contains(last, `"text":"ada@example.org"`) {
			t.Errorf("the record does not say what was typed: %s", last)
		}
	})
}
