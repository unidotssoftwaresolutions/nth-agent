package account

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── THE WORKSPACE'S NAME, THE APPS TO CHOOSE FROM, AND A CODE THAT WAITS ─────────────────────────────────────────────

const betaID = "55555555-5555-4555-8555-555555555555"

// twoShops is a server with two apps of one package.
func twoShops() *standin.Server {
	s := standin.New()
	s.Apps = append(s.Apps, standin.App{ID: betaID, Name: "Shop (beta)", PackageID: shop, Platform: "Android"})
	return s
}

// What NthCase's own report says it answers, word for word. A … is a value that is another one each time.
const (
	saidWithTokens = `{ "access_token": "…", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "…", "scope": "…", "workspace_name": "Acme" }`
	saidWhichApp   = `{ "success": false, "code": "app_ambiguous", "message": "Acme has 2 apps for com.example.shop: Shop and Shop (beta). Which one?",
  "data": { "apps": [ { "id": "…", "name": "Shop" }, { "id": "…", "name": "Shop (beta)" } ] } }`
)

// like is whether got has every field want has, with its value. It may have more.
func like(want, got any) bool {
	switch want := want.(type) {
	case map[string]any:
		got, ok := got.(map[string]any)
		for name, value := range want {
			ok = ok && like(value, got[name])
		}
		return ok
	case []any:
		got, ok := got.([]any)
		ok = ok && len(got) == len(want)
		for i := 0; ok && i < len(want); i++ {
			ok = like(want[i], got[i])
		}
		return ok
	case string:
		if want == "…" {
			text, ok := got.(string)
			return ok && text != ""
		}
	}
	return reflect.DeepEqual(want, got)
}

// The stand-in answers as that report does, so the tests beside this one are about the real one.
func TestTheStandInSaysWhatNthCaseSays(t *testing.T) {
	s := twoShops()
	a := newAgent(t, s)
	a.save(aTest("x"), "")
	s.Connect()
	read := func(got answered, err error) (body map[string]any) {
		t.Helper()
		if err != nil || json.Unmarshal(got.body, &body) != nil {
			t.Fatalf("%v: %d", err, got.status)
		}
		return body
	}
	compare := func(what, report string, got map[string]any) {
		t.Helper()
		var want any
		if err := json.Unmarshal([]byte(report), &want); err != nil {
			t.Fatal(err)
		}
		if !like(want, got) {
			t.Errorf("%s is not what the report says: it has %d fields", what, len(got))
		}
	}
	got, tokens, err := a.form(t.Context(), "/oauth/token", url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "device_code": {a.asking.device}})
	answer := read(got, err)
	if compare("the token answer", saidWithTokens, answer); len(answer) != 6 {
		t.Errorf("the token answer has %d fields", len(answer))
	}
	got, _, err = a.form(t.Context(), "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}})
	if _, named := read(got, err)["workspace_name"]; named {
		t.Error("a refresh names the workspace, which the real one does not")
	}

	a = newAgent(t, s)
	a.link()
	a.save(aTest("x"), "")
	sent := s.Requests("/api/agent/saved-sessions")[0]
	got, err = a.ask(t.Context(), http.MethodPost, sent.Path, a.file().Access, "application/json", []byte(sent.Body), slow)
	if compare("which app", saidWhichApp, read(got, err)); got.status != http.StatusConflict {
		t.Errorf("which app is a %d", got.status)
	}
}

// changed has one text in what the sign-in server answers be another.
type changed struct {
	s        *standin.Server
	from, to string
}

func (c changed) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := c.s.RoundTrip(r)
	if err != nil || !strings.HasPrefix(r.URL.Path, "/oauth/token") {
		return response, err
	}
	body, _ := io.ReadAll(response.Body)
	response.Body = io.NopCloser(strings.NewReader(strings.Replace(string(body), c.from, c.to, 1)))
	return response, nil
}

// The first answer after connecting says where the computer is connected, whatever became of the save, and the next ones do not repeat it.
func TestTheFirstAnswerAfterConnectingNamesTheWorkspace(t *testing.T) {
	const door = "/api/agent/saved-sessions"
	const which = "Step 5 typed a secret. Which saved login is it? Shop has: Login (username, password)."
	secret := aTest("x")
	secret.Steps[1].Value, secret.Steps[1].Secret = "", true
	absent := aTest("x")
	absent.PackageID = "com.example.absent"
	const add = "com.example.absent is not in Acme yet. Add it here, then ask again: https://nthcase.com/add-app?workspace=33333333-3333-4333-8333-333333333333#app=com.example.absent"
	const unknown = "NthCase did not answer, so it is not known whether the test was saved. Ask again in a minute: it will not be saved twice."
	for name, c := range map[string]struct {
		test   teststeps.Save
		how    func(a agent)
		failed bool
		first  string
		next   string // "" when it is another answer by then
		kept   string
	}{
		"it waits for a login": {secret, func(agent) {}, true, "Connected to Acme. " + which, which, "Acme"},
		"the app is not there": {absent, func(agent) {}, true, "Connected to Acme. " + add, add, "Acme"},
		"the answer was lost":  {aTest("x"), func(a agent) { a.s.Lose(door) }, true, "Connected to Acme. " + unknown, "", "Acme"},
		"a sentence of its own": {aTest("x"), func(a agent) {
			a.s.Say(door, standin.Answer{Status: 200, Body: standin.Saved("notReady", standin.NotReady)})
		}, false, standin.NotReady, "", "Acme"},
		"an older server": {secret, func(a agent) { a.s.Older = true }, true, "Connected. " + which, which, ""},
		"null":            {secret, func(a agent) { a.Through = changed{a.s, `"Acme"`, "null"} }, true, "Connected. " + which, which, ""},
		"an empty name":   {secret, func(a agent) { a.Through = changed{a.s, `"Acme"`, `" "`} }, true, "Connected. " + which, which, ""},
		"no text at all":  {secret, func(a agent) { a.Through = changed{a.s, `"Acme"`, `{"a":7}`} }, true, "Connected. " + which, which, ""},
		"a name like markup": {secret, func(a agent) { a.Through = changed{a.s, `"Acme"`, `"<b>Ac\nme\u202e"`} }, true,
			"Connected to b>Ac me. " + which, which, "b>Ac me"},
	} {
		t.Run(name, func(t *testing.T) {
			s := standin.New()
			a := newAgent(t, s)
			a.save(c.test, "")
			s.Connect()
			c.how(a)
			if got, failed := a.save(c.test, ""); got != c.first || failed != c.failed {
				t.Errorf("failed=%v\n%s\nwant\n%s", failed, got, c.first)
			}
			if l := a.file(); l.Workspace != c.kept || l.Refresh == "" {
				t.Errorf("the workspace is kept as %q, want %q", l.Workspace, c.kept)
			}
			if got, _ := a.save(c.test, ""); c.next != "" && got != c.next {
				t.Errorf("then\n%s\nwant\n%s", got, c.next)
			}
			if done, err := a.Unlink(t.Context()); err != nil || c.next != "" && done != (Unlinked{true, c.kept, true}) {
				t.Errorf("unlink: %+v %v", done, err)
			}
		})
	}
}

// An answer nobody heard has said nothing, and a connection that has ended is not announced.
func TestConnectedIsSaidWhenItIsHeardAndTrue(t *testing.T) {
	secret := aTest("x")
	secret.Steps[1].Value, secret.Steps[1].Secret = "", true
	s := standin.New()
	a := newAgent(t, s)
	a.save(secret, "")
	s.Connect()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	a.Through = stops{s, stop}
	_, _ = a.Save(ctx, secret, "")
	a.Through = s
	a.refuses(secret, "Connected to Acme. Step 5 typed a secret. Which saved login is it? Shop has: Login (username, password).")

	a = newAgent(t, s)
	a.save(secret, "")
	s.Connect()
	a.Through = endsAtTheDoor{s}
	if got, _ := a.save(secret, ""); !strings.HasPrefix(got, "This computer is no longer linked to NthCase. Open this link and check the code ") {
		t.Errorf("ended before its first save: %s", got)
	}
}

// endsAtTheDoor has the person end the connection just before the first save arrives.
type endsAtTheDoor struct{ s *standin.Server }

func (e endsAtTheDoor) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		e.s.Disconnect()
	}
	return e.s.RoundTrip(r)
}

// A refresh does not say the name, and does not lose it.
func TestARenewedLinkKeepsItsWorkspace(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	s.Expire()
	s.Say("/api/agent/saved-sessions", standin.Answer{Status: 401})
	s.Say("/api/agent/saved-sessions", standin.Answer{Status: 400, Body: standin.Refused("save_refused", "Give the test a name.")})
	old := a.file()
	a.refuses(aTest("x"), "Give the test a name.")
	if now := a.file(); now.Refresh == old.Refresh || now.Workspace != "Acme" {
		t.Errorf("renewed=%v, and the workspace is %q", now.Refresh != old.Refresh, now.Workspace)
	}
}

// A file written before the name came with the tokens has none: it works, and learns the name from the first test that is saved.
func TestALinkWithNoNameStillWorks(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	l := a.file()
	nameless := fmt.Sprintf(`{"version":1,"id":%q,"accessToken":%q,"refreshToken":%q}`, l.ID, l.Access, l.Refresh)
	write := func() {
		t.Helper()
		if err := os.WriteFile(a.path(), []byte(nameless), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := private.File(a.path()); err != nil {
			t.Fatal(err)
		}
	}
	write()
	b := a.another()
	b.says(aTest("x"), `Connected to Acme. Saved "x": 2 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: `+standin.Page)
	if got := b.file().Workspace; got != "Acme" || len(s.Requests("/oauth/token")) != 1 {
		t.Errorf("the workspace is %q, after %d questions for tokens", got, len(s.Requests("/oauth/token")))
	}
	write()
	if done, err := b.Unlink(t.Context()); err != nil || done != (Unlinked{true, "", true}) || s.Live() != 0 {
		t.Errorf("%+v %v, %d connections", done, err, s.Live())
	}
}

// ── WHICH APP ────────────────────────────────────────────────────────────────────────────────────────────────────────

const apps = "/api/agent/apps"

// The answer to which app goes with the save that was asked about, once: another app after it is another save.
func TestAnotherAppIsAnotherSave(t *testing.T) {
	s := twoShops()
	a := newAgent(t, s)
	a.link()
	a.refuses(aTest("x"), "Acme has 2 apps for com.example.shop: Shop and Shop (beta). Which one?")
	s.Lose("/api/agent/saved-sessions")
	a.save(aTest("x"), "Shop (beta)") // saved there, and not heard of here
	for _, which := range []string{"Shop", "Shop (beta)"} {
		if got, failed := a.save(aTest("x"), which); failed || !strings.Contains(got, standin.Page) {
			t.Errorf("%s: %s", which, got)
		}
	}
	posts, _ := operations(t, s)
	if len(posts) != 4 || posts[0] != posts[1] || posts[2] == posts[0] || posts[3] != posts[0] || s.Tests() != 2 || len(s.Requests(apps)) != 0 {
		t.Errorf("sent as %v, %d tests, %d questions for the apps", posts, s.Tests(), len(s.Requests(apps)))
	}
	// A check that came with the answer makes it another test, and the apps are known all the same.
	checked := aTest("x")
	checked.Checks = []teststeps.Check{{After: 2, Shows: "Welcome"}}
	if got, failed := a.save(checked, "Shop (beta)"); failed || len(s.Requests(apps)) != 0 || s.Tests() != 3 {
		t.Errorf("%s", got)
	}
	// A test that was saved before anyone asked which app stays where it is.
	s = standin.New()
	a = newAgent(t, s)
	a.link()
	a.save(aTest("x"), "")
	s.Be(func() { s.Apps = twoShops().Apps })
	if got, failed := a.save(aTest("x"), betaID); failed || s.Tests() != 2 {
		t.Errorf("%s, %d tests", got, s.Tests())
	}
}

// A server that gives no ids with its question, or none that is one, is asked for its apps, as before.
func TestAnOlderServerIsAskedForItsApps(t *testing.T) {
	const which = "Acme has 2 apps for com.example.shop: Shop and Shop (beta). Which one?"
	for name, how := range map[string]func(s *standin.Server){
		"older": func(s *standin.Server) { s.Older = true },
		"no data": func(s *standin.Server) {
			s.Say("/api/", standin.Answer{Status: 409, Body: standin.Refused("app_ambiguous", which)})
		},
		"no ids": func(s *standin.Server) {
			s.Say("/api/", standin.Answer{Status: 409, Body: `{"success":false,"code":"app_ambiguous","message":"` + which + `","data":{"apps":[{"id":"../x","name":"Shop (beta)"},{"name":"Shop"}]}}`})
		},
		"no list": func(s *standin.Server) {
			s.Say("/api/", standin.Answer{Status: 409, Body: `{"success":false,"code":"app_ambiguous","message":"` + which + `","data":{"apps":"Shop"}}`})
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := twoShops()
			a := newAgent(t, s)
			a.link()
			how(s)
			a.refuses(aTest("x"), which)
			s.Say(apps, standin.Answer{Status: 502, Body: gateway})
			if got, failed := a.save(aTest("x"), "Shop (beta)"); !failed || got != badNow {
				t.Errorf("the list could not be read: %s", got)
			}
			if got, failed := a.save(aTest("x"), "Nothing"); !failed || got != "None of the apps for com.example.shop there has that name, so nothing was saved. Give app as one of these: Shop, Shop (beta)." {
				t.Errorf("%s", got)
			}
			if got, failed := a.save(aTest("x"), "Shop (beta)"); failed || !strings.Contains(got, standin.Page) {
				t.Errorf("%s", got)
			}
			sent := s.Requests("/api/agent/saved-sessions")
			if last := sent[len(sent)-1].Body; !strings.Contains(last, `"appId":"`+betaID+`"`) || len(s.Requests(apps)) != 3 {
				t.Errorf("sent %s, after %d questions for the apps", last, len(s.Requests(apps)))
			}
		})
	}
}

// ── A CODE THAT WAITS FOR ITS PERSON ─────────────────────────────────────────────────────────────────────────────────

// However long ago a code was given, NthCase is asked with it, once, and its answer decides.
func TestNoCodeIsDroppedByTheClock(t *testing.T) {
	ranOut := "That link ran out. Here is a new one, with the code MPXD-3175: " + pageOf(code2)
	saved := `Connected to Acme. Saved "x": 2 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: ` + standin.Page
	for name, c := range map[string]struct {
		at14   func(s *standin.Server)
		asked  time.Duration // after the code was given
		says   string
		tokens int // connections that hold
	}{
		"approved at 14, asked at 16":         {(*standin.Server).Connect, 16 * time.Minute, saved, 1},
		"approved at 14, asked at 74":         {(*standin.Server).Connect, 74 * time.Minute, saved, 1},
		"approved at 14, asked at 76":         {(*standin.Server).Connect, 76 * time.Minute, ranOut, 0},
		"never approved, asked at 16":         {func(*standin.Server) {}, 16 * time.Minute, ranOut, 0},
		"cancelled at 14, asked at 16":        {(*standin.Server).Cancel, 16 * time.Minute, "It was not connected, so nothing is saved.", 0},
		"approved and ended at 14, asked, 16": {func(s *standin.Server) { s.Connect(); s.Disconnect() }, 16 * time.Minute, "It was not connected, so nothing is saved.", 0},
	} {
		t.Run(name, func(t *testing.T) {
			inNoTime(t, func(t *testing.T) {
				s := standin.New()
				a := newAgent(t, s)
				began := time.Now()
				a.says(aTest("x"), firstLink(code1, pageOf(code1)))
				device := a.asking.device
				time.Sleep(14 * time.Minute)
				c.at14(s)
				time.Sleep(c.asked - time.Since(began))
				a.says(aTest("x"), c.says)
				asked := s.Requests("/oauth/token")
				if len(asked) != 1 {
					t.Fatalf("%d questions with the code", len(asked))
				}
				if fields, _ := url.ParseQuery(asked[0].Body); fields.Get("device_code") != device {
					t.Error("it was asked with another code")
				}
				if s.Live() != c.tokens || s.Tests() != c.tokens {
					t.Errorf("%d connections, %d tests", s.Live(), s.Tests())
				}
			})
		})
	}
}
