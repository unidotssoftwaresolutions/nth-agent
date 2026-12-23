package drive

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── SAVING WHAT THIS SESSION DID AS A TEST ───────────────────────────────────────────────────────────────────────────
//
// WHAT IS SENT IS MADE OF teststeps.Of'S STEPS AND NOTHING ELSE. The AI tool gives a name, a range, checks, the names of saved logins and an
// app; there is no argument for an action or an address. The address on a check is the agent's own (checks.go). This file only makes the save: what can
// be refused without asking NthCase is refused here, and Account, which has the network this package has not, sends the rest.

// Account saves a test in the workspace this computer is linked to (internal/account), or says what has to happen first. which is the app the
// person chose, "" when nobody asked. Its words are shown as they are; saved says that NthCase took the test.
type Account interface {
	SaveTest(ctx context.Context, test teststeps.Save, which string) (words string, failed, saved bool)
}

// saveTest is the tool save_test.
func (d *Desk) saveTest(ctx context.Context, g given) mcp.Answer {
	test, phone, err := d.toSave(g)
	if err != nil {
		return failed(err)
	}
	words, no, saved := d.Account.SaveTest(ctx, test, g.text("app"))
	told := ""
	if on := d.driverOf(test.Platform); on != nil {
		told = on.Words(phone).Saved
	}
	if about := test.PackageID + "\n" + told; saved && told != "" && !d.toldSaved[about] {
		// ONCE AN APP'S TEST IS SAVED, AND ONCE ONLY: it is then that the person can run it, and every later save would say it again.
		if d.toldSaved == nil {
			d.toldSaved = map[string]bool{}
		}
		d.toldSaved[about] = true
		words += "\n" + told
	}
	a := answer(words)
	a.Failed = no
	return a
}

// loginShape is a saved login's field: the login's name, a dot, and which of its two fields.
var loginShape = regexp.MustCompile(`^[^{}\pC]*[^{}\pC\s][^{}\pC]*\.(username|password)$`)

// toSave is the save a call asks for and the phone its steps were done on, or why there is none.
func (d *Desk) toSave(g given) (save teststeps.Save, phone string, err error) {
	from, to, err := d.rangeOf(g)
	if err != nil {
		return save, "", err
	}
	t := d.test(from, to)
	holes := t.Holes()
	switch {
	case len(t.Steps) == 0:
		return save, "", trouble{testWords(t)}
	case len(holes) > 0:
		return save, "", trouble{holeWords(t, holes)}
	case !t.Opened:
		return save, "", trouble{notOpened}
	}
	// A SECRET IS NOT SENT IN THE AI TOOL'S OWN WORDS EITHER.
	for _, words := range append(wordsIn(g), wordsIn(append(g.list("checks"), g.list("secrets")...)...)...) {
		if d.mask(words) != words {
			return save, "", sayf("The name, a check or a login holds a text that was typed as a secret, so nothing was sent. Say it without that text.")
		}
	}

	logins := map[int]string{}
	for _, s := range g.list("secrets") {
		n := int(*s.number("step"))
		at := t.At(n)
		for at >= 0 && t.Steps[at].Kind == "enter" && slices.Contains(t.Steps[at].Actions, n) && at > 0 {
			at-- // a text and its Enter have one number
		}
		switch {
		case at < 0 || t.Steps[at].Kind != "type" || !slices.Contains(t.Steps[at].Actions, n):
			return save, "", sayf("Step %d typed nothing that this test has, so it takes no saved login. Call test_steps to see the steps.", n)
		case !loginShape.MatchString(s.text("login")):
			return save, "", sayf("A saved login is named as Login.password or Login.username: its name, a dot, and which of the two. Ask the person for its name, not for the password.")
		}
		logins[at] = s.text("login")
	}
	save = teststeps.Save{PackageID: t.App, Platform: t.Platform, Name: g.text("name"), Steps: t.Saved(logins)}
	for _, c := range g.list("checks") {
		after := len(t.Steps)
		if n := c.number("after"); n != nil {
			if after = t.At(int(*n)) + 1; after == 0 {
				return save, "", sayf("Step %s is not a step of this test, so nothing can be checked after it. Call test_steps to see the steps.", fmt.Sprint(int(*n)))
			}
		}
		selector, err := d.reads(t, after-1, c)
		if err != nil {
			return save, "", err
		}
		save.Checks = append(save.Checks, teststeps.Check{After: after, Shows: d.asShown(t, after-1, c.text("shows")), Check: c.text("check"), Selector: selector})
	}
	return save, t.Phone, nil
}

// wordsIn is every text among the arguments.
func wordsIn(all ...given) (words []string) {
	for _, g := range all {
		for _, v := range g.raw {
			if s, ok := v.(string); ok {
				words = append(words, s)
			}
		}
	}
	return words
}
