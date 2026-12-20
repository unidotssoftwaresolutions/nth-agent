package account

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── LINKING: A LINK AND A SHORT CODE ─────────────────────────────────────────────────────────────────────────────────
//
// The first save_test asks for a code and answers with the link. The person opens it, compares the code and presses Connect. The next save_test
// asks whether they have, for waitsFor at most. Between the two nothing is asked.
//
// NO CODE IS DROPPED BY THE CLOCK HERE, however long ago it was given: one the person approved in time can be collected for a while after it ran
// out, so NthCase is asked with it, and what it answers decides.

// signIn is a link the person has been given. The device code is what the tokens are given for: it is never shown and never written down.
type signIn struct {
	device, code string
	every        time.Duration // between two questions
	next         time.Time     // the next one may not be sooner
}

// waitsFor is about how long one call waits for the person.
const waitsFor = 20 * time.Second

var (
	codeShape = regexp.MustCompile(`^[A-Z0-9]{2,12}(-[A-Z0-9]{2,12}){0,3}$`)
	pageShape = regexp.MustCompile(`^` + regexp.QuoteMeta(website) + `[A-Za-z0-9/_.~?=&%-]+$`)
)

// begin asks for a code, and says the words with it and the link in them. The link carries the app behind a #, which a browser keeps to itself
// until the person presses Connect. app is what follows the #: appOf's.
func (a *Account) begin(ctx context.Context, app string, say func(code, page string) string) error {
	a.asking, a.news = nil, ""
	got, t, err := a.form(ctx, "/oauth/device_authorization", url.Values{"scope": {"tests.save"}})
	switch {
	case err != nil:
		return unreachable
	case got.status != http.StatusOK || t.DeviceCode == "" || !codeShape.MatchString(t.UserCode) || !pageShape.MatchString(t.VerificationURI):
		return notNow(got)
	}
	// RFC 8628 §3.2: five seconds when the server names none.
	a.asking = &signIn{device: t.DeviceCode, code: t.UserCode, every: time.Duration(max(t.Interval, 0)) * time.Second}
	if a.asking.every == 0 {
		a.asking.every = 5 * time.Second
	}
	return trouble{words: say(t.UserCode, t.VerificationURI+"#"+app), waits: true}
}

// unnamed is the platform a link means when it names none, as every link of an agent before it could name one does.
const unnamed = "Android"

// appOf is what a link says of the test's app after its #: the app's id, and its platform unless that is the one a link means without it.
// NthCase's page refuses an empty or unknown platform, so one is never sent empty.
func appOf(test teststeps.Save) string {
	words := "app=" + url.QueryEscape(test.PackageID)
	if p := strings.ToLower(strings.TrimSpace(test.Platform)); p != "" && !strings.EqualFold(p, unnamed) {
		words += "&platform=" + url.QueryEscape(p)
	}
	return words
}

// The sentences with a link in them.
func firstLink(code, page string) string {
	return "Nothing is saved yet. Open this link, check that it shows " + code + ", and connect NthCase. Then ask again: " + page
}
func afterOneRanOut(code, page string) string {
	return "That link ran out. Here is a new one, with the code " + code + ": " + page
}
func afterOneWasLost(code, page string) string {
	return "The connection was not finished, so nothing is saved yet. Open this new link, check that it shows " + code + ", and connect NthCase. Then ask again: " + page
}
func afterItEnded(code, page string) string {
	return "This computer is no longer linked to NthCase. Open this link and check the code " + code + ", then ask again: " + page
}

// connectedTo is what the first answer after connecting begins with.
func connectedTo(workspace string) string {
	if workspace == "" {
		return "Connected."
	}
	return "Connected to " + workspace + "."
}

// finish asks whether the person has pressed Connect, one question at a time, as far apart as NthCase wants them. It is the link once they have.
func (a *Account) finish(ctx context.Context, app string) (link, error) {
	s := a.asking
	until := time.Now().Add(waitsFor)
	for {
		if s.next.After(until) {
			return link{}, waitsf("Still waiting for you to finish in the browser. The code is %s. Then ask again.", s.code)
		}
		select {
		case <-ctx.Done():
			return link{}, ctx.Err()
		case <-time.After(time.Until(s.next)):
		}
		got, t, err := a.form(ctx, "/oauth/token", url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {s.device}})
		s.next = time.Now().Add(s.every)
		switch {
		case errors.Is(err, errUnreached):
			return link{}, unreachable // it was never asked, so the code is as good as before
		case err == nil && got.status == http.StatusOK && t.Access != "" && t.Refresh != "":
			a.asking = nil
			l, tried := a.newLink(t), false
			err := a.locked(context.WithoutCancel(ctx), func() error { tried = true; return a.keep(ctx, l) })
			if !tried { // the file could not be had at all, so nobody here would hold the connection
				_ = a.revoke(ctx, l)
			}
			if err == nil {
				a.news = connectedTo(l.Workspace)
			}
			return l, err
		case err == nil && t.Error == "authorization_pending":
		case err == nil && t.Error == "slow_down":
			s.every += 5 * time.Second
			s.next = time.Now().Add(s.every)
		case err == nil && t.Error == "access_denied":
			a.asking = nil
			return link{}, waitsf("It was not connected, so nothing is saved.")
		case err == nil && t.Error == "expired_token":
			return link{}, a.begin(ctx, app, afterOneRanOut)
		case err == nil && got.status == http.StatusTooManyRequests:
			wait := max(got.wait, s.every)
			if s.next = time.Now().Add(wait); s.next.After(until) {
				return link{}, waitsf("NthCase asks to wait %s, so nothing is saved yet. Ask again then. The code is still %s.", in(wait), s.code)
			}
		default:
			// invalid_grant, or NO ANSWER THAT CAN BE READ. The lost one may have brought the tokens, and a code asked with twice ends the
			// connection it made, so this one is never sent again.
			return link{}, a.begin(ctx, app, afterOneWasLost)
		}
	}
}

// ── WHAT NTHCASE SAYS, AS IT SAYS IT ─────────────────────────────────────────────────────────────────────────────────

// mostSaid bounds a sentence: several times the longest NthCase has.
const mostSaid = 4000

// aTag is the < of something an AI tool could read as a tag.
var aTag = regexp.MustCompile(`<([A-Za-z/!?])`)

// plain is a sentence from outside this program fit to be shown: nothing in it that a terminal or an AI tool would obey, and no token. WHAT IS
// LEFT IS NOT TOUCHED: no word is added, changed or cut, below a bound no real sentence comes near.
func (a *Account) plain(s string) string {
	for _, secret := range a.held {
		s = strings.ReplaceAll(s, secret, "")
	}
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r): // control characters, and those that show nothing or turn the writing round
			return -1
		}
		return r
	}, s))
	s = strings.ReplaceAll(s, "`", "")
	for aTag.MatchString(s) { // <<b> leaves another behind
		s = aTag.ReplaceAllString(s, "$1")
	}
	s = strings.ReplaceAll(s, "](", "] (") // a link whose words say another place than it goes to
	if r := []rune(s); len(r) > mostSaid {
		s = string(r[:mostSaid-1]) + "…"
	}
	for _, secret := range a.held { // one that was broken up by what is now gone
		s = strings.ReplaceAll(s, secret, "")
	}
	return s
}
