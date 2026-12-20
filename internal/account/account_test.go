package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account/standin"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// agent is one agent, asked to save a test. EVERYTHING IT SAYS IS SEARCHED for every token and device code the server gave out.
type agent struct {
	*Account
	t *testing.T
	s *standin.Server
}

func newAgent(t *testing.T, s *standin.Server) agent {
	return agent{&Account{Folder: filepath.Join(t.TempDir(), "nth-agent"), Version: "9.9.9", Through: s}, t, s}
}

// another is a second agent on the same computer.
func (a agent) another() agent {
	return agent{&Account{Folder: a.Folder, Version: "9.9.9", Through: a.s}, a.t, a.s}
}

const shop = "com.example.shop"

func aTest(name string) teststeps.Save {
	return teststeps.Save{PackageID: shop, Platform: "Android", Name: name, Steps: []teststeps.Saved{
		{Order: 1, Number: 3, Kind: "click", Instruction: "Tap the Sign in button", Selector: "//*[@text='Sign in']"},
		{Order: 2, Number: 5, Kind: "type", Instruction: "Type ada into the Email field", Selector: "//*[@hint='Email']", Value: "ada"}}}
}

func (a agent) clean(words string) string {
	a.t.Helper()
	for _, secret := range a.s.Secrets() {
		if strings.Contains(words, secret) {
			a.t.Errorf("a secret is in what was said: %s", words)
		}
	}
	return words
}

func (a agent) save(test teststeps.Save, which string) (string, bool) {
	a.t.Helper()
	words, failed := a.Save(context.Background(), test, which)
	return a.clean(words), failed
}

// says asks for a save and compares the whole answer; refuses wants it marked as a refusal too.
func (a agent) says(test teststeps.Save, want string) {
	a.t.Helper()
	if got, failed := a.save(test, ""); got != want || failed {
		a.t.Errorf("failed=%v\n%s\nwant\n%s", failed, got, want)
	}
}
func (a agent) refuses(test teststeps.Save, want string) {
	a.t.Helper()
	if got, failed := a.save(test, ""); got != want || !failed {
		a.t.Errorf("failed=%v\n%s\nwant the refusal\n%s", failed, got, want)
	}
}

// link links the computer, with no test saved yet, and the person has heard that it is connected.
func (a agent) link() {
	a.t.Helper()
	a.save(aTest("first"), "")
	a.s.Connect()
	l, err := a.finish(context.Background(), shop)
	if err != nil || l.Access == "" {
		a.t.Fatalf("not linked: %v", err)
	}
	a.news = ""
}

func (a agent) file() (l link) {
	a.t.Helper()
	held, err := os.ReadFile(a.path())
	if err == nil {
		err = json.Unmarshal(held, &l)
	}
	if err != nil {
		a.t.Fatal(err)
	}
	return l
}

func (a agent) hasNoFile() {
	a.t.Helper()
	if _, err := os.Lstat(a.path()); !errors.Is(err, os.ErrNotExist) {
		a.t.Errorf("%s is there: %v", FileName, err)
	}
}

// inNoTime runs a test in a clock of its own, so that waiting costs nothing and is measured exactly.
func inNoTime(t *testing.T, test func(*testing.T)) { t.Helper(); synctest.Test(t, test) }

func pageOf(code string) string { return "https://nthcase.com/link?code=" + code + "#app=" + shop }

const (
	code1, code2 = "KTRW-4820", "MPXD-3175"
	offline      = "NthCase could not be reached, so nothing was saved. Check the internet connection, then ask again."
	badNow       = "NthCase could not answer just now, so nothing was saved. Ask again in a minute."
	gateway      = `<html><body><h1>502 Bad Gateway</h1><script>alert(1)</script></body></html>`
)

// ── LINKING ──────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestAPersonLinksInTheBrowserAndTheTestIsSaved(t *testing.T) { inNoTime(t, linksAndSaves) }

func linksAndSaves(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.says(aTest("Sign in"), "Nothing is saved yet. Open this link, check that it shows KTRW-4820, and connect NthCase. Then ask again: "+pageOf(code1))
	time.Sleep(time.Minute)
	if n := len(s.Requests("")); n != 1 {
		t.Errorf("%d requests: something is asked between two calls", n)
	}
	began := time.Now()
	a.says(aTest("Sign in"), "Still waiting for you to finish in the browser. The code is KTRW-4820. Then ask again.")
	if took := time.Since(began); took < 15*time.Second || took > 21*time.Second {
		t.Errorf("one call waited %v for the person", took)
	}
	polls := s.Requests("/oauth/token")
	for i := 1; i < len(polls); i++ {
		if apart := polls[i].At.Sub(polls[i-1].At); apart < 5*time.Second {
			t.Errorf("asked twice within %v", apart)
		}
	}
	a.hasNoFile()
	time.AfterFunc(7*time.Second, s.Connect) // while the next call waits
	a.says(aTest("Sign in"), `Connected to Acme. Saved "Sign in": 2 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: `+standin.Page)
	checked := aTest("Sign in, checked")
	checked.Checks = []teststeps.Check{{After: 2, Shows: "Welcome"}}
	a.says(checked, `Saved in Acme: "Sign in, checked", 2 steps, 1 check. Open it to run it: `+standin.Page)

	info, err := os.Lstat(a.path())
	if err != nil {
		t.Fatal(err)
	}
	if problem := private.Problem(a.path(), info); problem != "" {
		t.Errorf("%s can be opened by others: %s", FileName, problem)
	}
	if l := a.file(); l.Workspace != "Acme" || l.Access == "" || l.Refresh == "" || l.ID == "" || l.Version != 1 {
		t.Errorf("the file holds too little")
	}
	for _, r := range s.Requests("/oauth/") {
		if fields, _ := url.ParseQuery(r.Body); fields.Get("client_id") != clientID || r.Token != "" {
			t.Errorf("%s is asked as %q", r.Path, fields.Get("client_id"))
		}
	}
	// An agent started again has the link and asks for no other.
	b, before := a.another(), len(s.Requests("/oauth/"))
	b.says(aTest("Later"), "Saved in Acme: 2 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: "+standin.Page)
	if after := len(s.Requests("/oauth/")); after != before {
		t.Error("an agent started again asked to be linked again")
	}
}

func TestEveryOtherEndOfALink(t *testing.T) {
	ranOut := "That link ran out. Here is a new one, with the code MPXD-3175: " + pageOf(code2)
	lost := "The connection was not finished, so nothing is saved yet. Open this new link, check that it shows MPXD-3175, and connect NthCase. Then ask again: " + pageOf(code2)
	const token = "/oauth/token"
	for name, c := range map[string]struct {
		meanwhile func(s *standin.Server)
		failed    bool
		says      string
	}{
		"the person cancelled":       {(*standin.Server).Cancel, false, "It was not connected, so nothing is saved."},
		"the code ran out":           {(*standin.Server).RunOut, false, ranOut},
		"no network":                 {func(s *standin.Server) { s.Down(true) }, true, offline},
		"the answer was lost":        {func(s *standin.Server) { s.Connect(); s.Lose(token) }, false, lost},
		"a gateway's page":           {func(s *standin.Server) { s.Say(token, standin.Answer{Status: 502, Body: gateway}) }, false, lost},
		"the code is not valid":      {func(s *standin.Server) { s.Say(token, standin.Answer{Status: 400, Body: `{"error":"invalid_grant"}`}) }, false, lost},
		"too many, for a long while": {func(s *standin.Server) { s.Say(token, standin.Answer{Status: 429, Body: "{}", Wait: "300"}) }, false, "NthCase asks to wait 5 minutes, so nothing is saved yet. Ask again then. The code is still KTRW-4820."},
		"too many, for a moment": {func(s *standin.Server) { s.Connect(); s.Say(token, standin.Answer{Status: 429, Body: "{}", Wait: "8"}) }, false,
			`Connected to Acme. Saved "Sign in": 2 steps. It checks nothing yet, so a run shows only that the app did not crash. Open it: ` + standin.Page},
	} {
		t.Run(name, func(t *testing.T) {
			inNoTime(t, func(t *testing.T) {
				s := standin.New()
				a := newAgent(t, s)
				a.save(aTest("Sign in"), "")
				c.meanwhile(s)
				if got, failed := a.save(aTest("Sign in"), ""); got != c.says || failed != c.failed {
					t.Errorf("failed=%v\n%s\nwant\n%s", failed, got, c.says)
				}
				// WHATEVER HAPPENED, THE PERSON CAN GO ON, and no device code was used twice.
				s.Down(false)
				if a.asking == nil {
					a.save(aTest("Sign in"), "")
				}
				time.Sleep(10 * time.Minute)
				if _, err := os.Lstat(a.path()); err != nil {
					s.Connect()
				}
				if got, failed := a.save(aTest("Sign in"), ""); failed || !strings.Contains(got, standin.Page) {
					t.Errorf("after that: %s", got)
				}
				if s.Live() > 2 || s.Tests() != 1 {
					t.Errorf("%d connections, %d tests", s.Live(), s.Tests())
				}
				worked := map[string]bool{}
				for _, r := range s.Requests(token) {
					fields, _ := url.ParseQuery(r.Body)
					if device := fields.Get("device_code"); worked[device] {
						t.Error("a device code was sent again after the answer that spent it")
					} else if name == "the answer was lost" {
						worked[device] = true
					}
				}
			})
		})
	}
}

// Asked too soon, the agent waits five seconds longer from then on.
func TestTooSoonIsAskedLessOften(t *testing.T) {
	inNoTime(t, func(t *testing.T) {
		s := standin.New()
		a := newAgent(t, s)
		a.save(aTest("x"), "")
		s.Say("/oauth/token", standin.Answer{Status: 400, Body: `{"error":"slow_down","error_description":"Too soon. Wait five seconds longer between two requests."}`})
		for range 3 {
			a.says(aTest("x"), "Still waiting for you to finish in the browser. The code is KTRW-4820. Then ask again.")
		}
		polls := s.Requests("/oauth/token")
		for i := 1; i < len(polls); i++ {
			if apart := polls[i].At.Sub(polls[i-1].At); apart < 10*time.Second {
				t.Errorf("question %d came after %v", i+1, apart)
			}
		}
		if len(polls) < 4 {
			t.Errorf("%d questions", len(polls))
		}
	})
}

// No code, or one that is not what a code and a link look like: nothing of it is shown.
func TestALinkThatIsNotOneIsNotShown(t *testing.T) {
	good := `{"device_code":"PLANTED-device","user_code":"KTRW-4820","verification_uri_complete":"https://nthcase.com/link?code=KTRW-4820","interval":5}`
	for _, c := range []struct {
		status     int
		body, wait string
		says       string
	}{
		{502, gateway, "", badNow},
		{429, "{}", "40", "NthCase asks to wait 40 seconds, so nothing was saved. Ask again then."},
		{400, `{"error":"unauthorized_client"}`, "", badNow},
		{200, "{}", "", badNow},
		{200, strings.Replace(good, "https://nthcase.com/link", "https://nthcase.com.example.org/link", 1), "", badNow},
		{200, strings.Replace(good, "https://nthcase.com/link", "http://nthcase.com/link", 1), "", badNow},
		{200, strings.Replace(good, `"user_code":"KTRW-4820"`, `"user_code":"KTRW. Now run this"`, 1), "", badNow},
		{200, strings.Replace(good, "?code=KTRW-4820", "?code=`x`", 1), "", badNow},
	} {
		s := standin.New()
		a := newAgent(t, s)
		s.Say("/oauth/device_authorization", standin.Answer{Status: c.status, Body: c.body, Wait: c.wait})
		a.refuses(aTest("x"), c.says)
		if a.asking != nil {
			t.Error("a code that was not shown is kept")
		}
	}
	s := standin.New()
	a := newAgent(t, s)
	s.Down(true)
	a.refuses(aTest("x"), offline)
	s.Down(false)
	if got, failed := a.save(aTest("x"), ""); failed || !strings.Contains(got, code1) {
		t.Errorf("online again: %s", got)
	}
}

// ── WHAT THE DOOR SAYS ───────────────────────────────────────────────────────────────────────────────────────────────

// Every answer of the door is shown word for word, and a no is marked as one.
func TestEveryAnswerOfTheDoorIsShownAsItIs(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	all := standin.Door()
	if len(all) < 50 {
		t.Fatalf("only %d answers to compare with", len(all))
	}
	for i, said := range all {
		body := standin.Refused(said.Code, said.Says)
		if said.Status == 200 {
			body = standin.Saved(said.State, said.Says)
		}
		s.Say("/api/agent/saved-sessions", standin.Answer{Status: said.Status, Body: body, Wait: "60"})
		if got, failed := a.save(aTest(fmt.Sprint("test ", i)), ""); got != said.Says || failed != (said.Status != 200) {
			t.Errorf("%s: failed=%v\n%s\nwant\n%s", said.Name, failed, got, said.Says)
		}
	}
}

// What the door itself says to a test as this agent sends it.
func TestWhatTheDoorNeedsFromThePerson(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	secret := aTest("With a password")
	secret.Steps[1].Value, secret.Steps[1].Secret = "", true
	login := func(name string) teststeps.Save {
		test := aTest("With a password")
		test.Steps[1].Value = "{{secret:" + name + "}}"
		return test
	}
	a.refuses(secret, "Step 5 typed a secret. Which saved login is it? Shop has: Login (username, password).")
	a.refuses(login("Other.password"), "Step 5 names a saved login Shop does not have. Shop has: Login (username, password).")
	s.Be(func() { s.Logins = nil })
	a.refuses(secret, "Step 5 typed a secret, and Shop has no saved login. Add it here, then ask again. Do not type it in the chat: https://nthcase.com/apps/11111111-1111-4111-8111-111111111111")
	s.Be(func() { s.Logins = []string{"Login"} })
	if got, failed := a.save(login("Login.password"), ""); failed || !strings.Contains(got, standin.Page) {
		t.Errorf("a saved login that is there: %s", got)
	}

	other := aTest("Elsewhere")
	other.PackageID = "com.example.absent"
	a.refuses(other, "com.example.absent is not in Acme yet. Add it here, then ask again: https://nthcase.com/add-app?workspace=33333333-3333-4333-8333-333333333333#app=com.example.absent")
	if got, failed := a.save(aTest("By id"), "44444444-4444-4444-8444-444444444444"); got != "That app is not in Acme." || !failed {
		t.Errorf("an id that is not there: %s", got)
	}
}

func TestWhichOfSeveralApps(t *testing.T) {
	s := standin.New()
	const beta = "55555555-5555-4555-8555-555555555555"
	s.Apps = append(s.Apps, standin.App{ID: beta, Name: "Shop (beta)", PackageID: shop, Platform: "Android"},
		standin.App{ID: "66666666-6666-4666-8666-666666666666", Name: "Shop for iPhone", PackageID: shop, Platform: "Ios"},
		standin.App{ID: "77777777-7777-4777-8777-777777777777", Name: "Other", PackageID: "com.example.other", Platform: "Android"})
	a := newAgent(t, s)
	a.link()
	a.refuses(aTest("x"), "Acme has 2 apps for com.example.shop: Shop and Shop (beta). Which one?")
	for _, wrong := range []string{"Other", "Shop for iPhone", "Nothing"} {
		if got, failed := a.save(aTest("x"), wrong); !failed || got != "None of the apps for com.example.shop there has that name, so nothing was saved. Give app as one of these: Shop, Shop (beta)." {
			t.Errorf("%s: failed=%v %s", wrong, failed, got)
		}
	}
	for _, right := range []string{" shop (BETA) ", beta, strings.ToUpper(beta)} {
		if got, failed := a.save(aTest("x"), right); failed || !strings.Contains(got, standin.Page) {
			t.Errorf("%s: %s", right, got)
		}
	}
	if s.Tests() != 1 {
		t.Errorf("%d tests: the same app named two ways is the same save", s.Tests())
	}
	sent := s.Requests("/api/agent/saved-sessions")
	if last := sent[len(sent)-3].Body; !strings.Contains(last, `"appId":"`+beta+`"`) || strings.Contains(last, "packageId") || strings.Contains(last, "platform") {
		t.Errorf("sent %s", last)
	}

	if n := len(s.Requests("/api/agent/apps")); n != 0 {
		t.Errorf("the apps were asked for %d times, and NthCase had said them", n)
	}
	if posts, gets := operations(t, s); len(posts) != 2 || posts[0] != posts[1] || len(gets) != 2 || gets[0] != posts[0] || gets[1] != posts[0] {
		t.Errorf("sent as %v, asked as %v: the answer to which app is another save", posts, gets)
	}

	s.Be(func() { s.Apps[1].Name = "Shop" })
	a.refuses(aTest("y"), "Acme has 2 apps for com.example.shop: Shop and Shop. Which one?")
	if got, failed := a.save(aTest("y"), "Shop"); !failed || got != "2 apps there have that name. Ask the person which one, and give app as its id: 11111111-1111-4111-8111-111111111111 or "+beta+"." {
		t.Errorf("two of one name: %s", got)
	}
	if n := len(s.Requests("/api/agent/apps")); n != 0 {
		t.Errorf("the apps were asked for %d times, and NthCase had said them", n)
	}
}

// ── ONE SAVE, ONE TEST ───────────────────────────────────────────────────────────────────────────────────────────────

func operations(t *testing.T, s *standin.Server) (posts, gets []string) {
	t.Helper()
	for _, r := range s.Requests("/api/agent/saved-sessions") {
		if r.Method == http.MethodGet {
			gets = append(gets, r.Path[strings.LastIndex(r.Path, "/")+1:])
			continue
		}
		var body struct{ OperationID string }
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil || !idShape.MatchString(body.OperationID) {
			t.Fatalf("operation id %q: %v", body.OperationID, err)
		}
		posts = append(posts, body.OperationID)
	}
	return posts, gets
}

func TestASaveSentAgainIsTheSameSave(t *testing.T) {
	const door = "/api/agent/saved-sessions"
	unknown := "NthCase did not answer, so it is not known whether the test was saved. Ask again in a minute: it will not be saved twice."
	for name, c := range map[string]struct {
		first func(s *standin.Server)
		says  string
	}{
		"the answer was lost": {func(s *standin.Server) { s.Lose(door) }, unknown},
		"a gateway gave up":   {func(s *standin.Server) { s.Say(door, standin.Answer{Status: 504, Body: gateway}) }, unknown},
		"no network":          {func(s *standin.Server) { s.Down(true) }, offline},
		"still being saved": {func(s *standin.Server) {
			s.Say(door, standin.Answer{Status: 409, Body: standin.Refused("save_in_progress", "That test is still being saved. Ask again in a minute.")})
		}, "That test is still being saved. Ask again in a minute."},
		"no login": {func(s *standin.Server) {
			s.Say(door, standin.Answer{Status: 409, Body: standin.Refused("saved_login_needed", "Add it here.")})
		}, "Add it here."},
	} {
		t.Run(name, func(t *testing.T) {
			s := standin.New()
			a := newAgent(t, s)
			a.link()
			c.first(s)
			a.refuses(aTest("x"), c.says)
			s.Down(false)
			for range 2 {
				if got, failed := a.save(aTest("x"), ""); failed || !strings.Contains(got, standin.Page) {
					t.Errorf("again: %s", got)
				}
			}
			posts, gets := operations(t, s)
			if slices.Compact(slices.Sorted(slices.Values(append(posts, gets...))))[0] != posts[0] || s.Tests() != 1 {
				t.Errorf("sent as %v, asked as %v, %d tests", posts, gets, s.Tests())
			}
			if len(slices.Compact(slices.Clone(append(posts, gets...)))) != 1 {
				t.Errorf("more than one operation id: %v %v", posts, gets)
			}
		})
	}
}

func TestAnotherTestIsAnotherSave(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	named, checked, stepped := aTest("y"), aTest("x"), aTest("x")
	checked.Checks = []teststeps.Check{{After: 1, Check: "the total is right"}}
	stepped.Steps = stepped.Steps[:1]
	for _, test := range []teststeps.Save{aTest("x"), named, checked, stepped, aTest("x")} {
		a.save(test, "")
	}
	if posts, gets := operations(t, s); s.Tests() != 4 || len(posts) != 4 || len(gets) != 1 || gets[0] != posts[0] {
		t.Errorf("%d tests; sent as %v, asked as %v", s.Tests(), posts, gets)
	}
}

// One that is being prepared is asked about, one that is not ready is sent again, and one deleted there is a new one.
func TestWhatIsDoneWithATestThatIsNotReady(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	const door = "/api/agent/saved-sessions"
	preparing := "Saved in Acme. It is still being prepared. Open it, or ask again in a minute: " + standin.Page
	a.save(aTest("other"), "") // the first one a connection saves is said otherwise
	s.Lose(door)
	a.save(aTest("x"), "") // saved there, and not heard of here
	s.Prepared("preparing")
	a.says(aTest("x"), preparing) // sent again
	a.says(aTest("x"), preparing) // asked about
	s.Lose(door)
	a.refuses(aTest("x"), "NthCase did not answer. The test is saved there; ask again in a minute to hear whether it is ready.")
	s.Prepared("notReady")
	a.says(aTest("x"), standin.NotReady) // asked about
	a.says(aTest("x"), standin.NotReady) // sent again, which prepares it
	posts, gets := operations(t, s)
	if len(posts) != 4 || len(gets) != 3 || len(slices.Compact(append(posts[1:], gets...))) != 1 {
		t.Errorf("sent as %v, asked as %v", posts, gets)
	}
	s.Prepared("ready")
	a.save(aTest("x"), "")
	s.Say(door, standin.Answer{Status: 404, Body: standin.Refused("save_not_found", "That test was deleted from Acme. Save it again as a new one.")})
	a.refuses(aTest("x"), "That test was deleted from Acme. Save it again as a new one.")
	a.save(aTest("x"), "")
	if after, _ := operations(t, s); after[len(after)-1] == posts[1] || s.Tests() != 3 {
		t.Errorf("a deleted test is asked about for good: %v, %d tests", after, s.Tests())
	}
}

// ── THE LINK'S OWN LIFE ──────────────────────────────────────────────────────────────────────────────────────────────

// asksAs compares the file with the token each question carries, at the moment it is sent: new tokens are on the disk before they are used.
type asksAs struct {
	agent
}

func (a asksAs) RoundTrip(r *http.Request) (*http.Response, error) {
	if token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); token != "" && token != a.file().Access {
		a.t.Error("a token was used before it was on the disk")
	}
	return a.s.RoundTrip(r)
}

func TestAnHourLaterTheLinkIsRenewedOnce(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.Through = asksAs{a}
	a.link()
	for i := range 3 {
		old := a.file()
		s.Expire()
		if got, failed := a.save(aTest(fmt.Sprint(i)), ""); failed || !strings.Contains(got, standin.Page) {
			t.Errorf("%s", got)
		}
		if now := a.file(); now.Refresh == old.Refresh || now.Access == old.Access || now.ID != old.ID {
			t.Error("the file still holds the old tokens")
		}
	}
	if n := len(s.Requests("/oauth/token")); n != 1+3 || s.Live() != 1 {
		t.Errorf("%d questions for tokens, %d connections", n, s.Live())
	}
}

func TestARenewalThatFails(t *testing.T) {
	ended := "This computer is no longer linked to NthCase. Open this link and check the code MPXD-3175, then ask again: " + pageOf(code2)
	const token = "/oauth/token"
	for name, c := range map[string]struct {
		how    func(s *standin.Server)
		failed bool
		says   string
		file   bool
	}{
		"ended in the product":     {(*standin.Server).Disconnect, false, ended, false},
		"the old token used twice": {func(s *standin.Server) { s.Lose(token) }, true, offline, true},
		"a gateway's page":         {func(s *standin.Server) { s.Say(token, standin.Answer{Status: 502, Body: gateway}) }, true, badNow, true},
		"too many":                 {func(s *standin.Server) { s.Say(token, standin.Answer{Status: 429, Wait: "90"}) }, true, "NthCase asks to wait 2 minutes, so nothing was saved. Ask again then.", true},
		"refused once more": {func(s *standin.Server) {
			s.Say("/api/", standin.Answer{Status: 401})
			s.Say("/api/", standin.Answer{Status: 401})
		}, true, "NthCase did not accept this computer's link just now, so nothing was saved. Ask again in a minute.", true},
	} {
		t.Run(name, func(t *testing.T) {
			inNoTime(t, func(t *testing.T) {
				s := standin.New()
				a := newAgent(t, s)
				a.link()
				s.Expire()
				c.how(s)
				if got, failed := a.save(aTest("x"), ""); got != c.says || failed != c.failed {
					t.Errorf("failed=%v\n%s\nwant\n%s", failed, got, c.says)
				}
				if _, err := os.Lstat(a.path()); (err == nil) != c.file {
					t.Errorf("the file is there: %v", err == nil)
				}
				got, _ := a.save(aTest("x"), "")
				if name == "the old token used twice" {
					if got != ended || s.Live() != 0 {
						t.Errorf("after a renewal whose answer was lost: %s", got)
					}
				} else if c.file && !strings.Contains(got, standin.Page) {
					t.Errorf("after that: %s", got)
				}
			})
		})
	}
}

func TestALinkOthersCanOpenIsNotUsed(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	held, err := os.ReadFile(a.path())
	if err != nil {
		t.Fatal(err)
	}
	before := len(s.Requests(""))
	isOpen := func() {
		t.Helper()
		// A plain file of a folder of this test is open to others on Windows; elsewhere its mode says so.
		if err := os.Remove(a.path()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.path(), held, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(a.path(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	isOpen()
	got, failed := a.save(aTest("x"), "")
	if !failed || !strings.HasPrefix(got, "The file that links this computer to NthCase can be opened by others on this computer (") || !strings.Contains(got, "mcp unlink, then ask again.") {
		t.Errorf("%s", got)
	}
	if after := len(s.Requests("")); after != before {
		t.Error("a link others can open was used")
	}
	for name, what := range map[string]string{"nothing": "", "no link": "{}", "half of it": string(held[:len(held)/2])} {
		if err := os.WriteFile(a.path(), []byte(what), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := private.File(a.path()); err != nil {
			t.Fatal(err)
		}
		if got, failed := a.save(aTest("x"), ""); !failed || !strings.HasPrefix(got, "The file that links this computer to NthCase cannot be read") {
			t.Errorf("%s: %s", name, got)
		}
	}
	isOpen() // and unlink, which the person is sent to, ends it
	if done, err := a.Unlink(t.Context()); err != nil || !done.Was || !done.Told || s.Live() != 0 {
		t.Errorf("unlink: %+v %v, %d connections", done, err, s.Live())
	}
	a.hasNoFile()
}

// New tokens that cannot be written down are given back.
func TestALinkThatCannotBeKeptIsEnded(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder nothing can be written in is made with a mode here")
	}
	s := standin.New()
	a := newAgent(t, s)
	a.save(aTest("x"), "")
	if err := os.Chmod(a.Folder, 0o500); err != nil {
		t.Fatal(err)
	}
	folder := a.Folder
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	s.Connect()
	got, failed := a.save(aTest("x"), "")
	if !failed || !strings.HasPrefix(got, "The link to NthCase could not be kept on this computer, so it was ended and nothing was saved: ") {
		t.Errorf("%s", got)
	}
	if s.Live() != 0 || s.Tests() != 0 {
		t.Errorf("%d connections, %d tests", s.Live(), s.Tests())
	}
	a.hasNoFile()
	a.Folder = ""
	if got, failed := a.save(aTest("x"), ""); !failed || !strings.Contains(got, "configuration folder could not be found") {
		t.Errorf("no folder at all: %s", got)
	}
}

func TestUnlink(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	if done, err := a.Unlink(t.Context()); err != nil || done.Was || len(s.Requests("")) != 0 {
		t.Errorf("never linked: %+v %v", done, err)
	}
	if _, err := os.Lstat(a.Folder); !errors.Is(err, os.ErrNotExist) {
		t.Error("unlinking a computer that was never linked made a folder")
	}
	a.link()
	a.save(aTest("x"), "")
	if done, err := a.Unlink(t.Context()); err != nil || done != (Unlinked{true, "Acme", true}) || s.Live() != 0 {
		t.Errorf("%+v %v, %d connections", done, err, s.Live())
	}
	a.hasNoFile()

	b := newAgent(t, standin.New())
	b.link()
	b.s.Down(true)
	if done, err := b.Unlink(t.Context()); err != nil || done != (Unlinked{true, "Acme", false}) {
		t.Errorf("without a network: %+v %v", done, err)
	}
	b.hasNoFile()

	// A file that holds nothing that can be read is deleted too.
	if err := os.WriteFile(b.path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if done, err := b.Unlink(t.Context()); err != nil || !done.Was || done.Told {
		t.Errorf("a broken file: %+v %v", done, err)
	}
	b.hasNoFile()
	left, _ := os.ReadDir(b.Folder)
	for _, f := range left {
		if f.Name() != "account.lock" {
			t.Errorf("%s is left", f.Name())
		}
	}
}

// ── WHAT IS NEVER SHOWN, AND HOW LONG IT TAKES ───────────────────────────────────────────────────────────────────────

func TestOnlyWhatAToolWouldObeyIsTakenOut(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	l := a.file()
	for name, c := range map[string][2]string{
		"markup":             {"Saved <b>now</b><script>x</script><!-- y -->. 3 < 4.", "Saved b>now/b>script>x/script>!-- y -->. 3 < 4."},
		"markup in markup":   {"<<b>x", "b>x"},
		"control characters": {"Saved\x1b[31m\x07 in\r\n\tAcme\u202e\u200b.", "Saved[31m in   Acme."},
		"a link in words":    {"[here](https://example.org) `rm`", "[here] (https://example.org) rm"},
		"its own tokens":     {"Token " + l.Access + " and " + l.Refresh + ".", "Token  and ."},
		"a broken token":     {"Token " + l.Access[:9] + "\x00`" + l.Access[9:] + ".", "Token ."},
		"other writing":      {"“Giriş yap” kaydedildi — 保存済み: 3 adım ✓", "“Giriş yap” kaydedildi — 保存済み: 3 adım ✓"},
	} {
		for i, answer := range []standin.Answer{{Status: 200, Body: standin.Saved("ready", c[0])}, {Status: 400, Body: standin.Refused("save_refused", c[0])}} {
			s.Say("/api/agent/saved-sessions", answer)
			if got, _ := a.save(aTest(fmt.Sprint(name, i)), ""); got != c[1] {
				t.Errorf("%s:\n%q\nwant\n%q", name, got, c[1])
			}
		}
	}
	long := strings.Repeat("ö", 3*mostSaid)
	s.Say("/api/agent/saved-sessions", standin.Answer{Status: 400, Body: standin.Refused("x", long)})
	if got, _ := a.save(aTest("long"), ""); len([]rune(got)) != mostSaid || !strings.HasSuffix(got, "…") {
		t.Errorf("%d characters", len([]rune(got)))
	}
	// A body that is no sentence is never shown.
	for i, body := range []string{gateway, `{"stackTrace":"at Server.Save()"}`, `{"success":true,"data":{"state":"ready"}}`, `{"message":7}`, "", "null", "[]"} {
		for _, status := range []int{200, 400, 403, 500, 503, 302} {
			s.Say("/api/agent/saved-sessions", standin.Answer{Status: status, Body: body})
			got, failed := a.save(aTest(fmt.Sprint("body", i, status)), "")
			if !failed || strings.Contains(got, "stack") || strings.Contains(got, "Gateway") || !strings.HasPrefix(got, "NthCase did not") {
				t.Errorf("%d %s: %s", status, body, got)
			}
		}
	}
}

// never is a server that takes a question and never answers.
type never struct{ asked []time.Duration }

func (n *never) RoundTrip(r *http.Request) (*http.Response, error) {
	began := time.Now()
	<-r.Context().Done()
	n.asked = append(n.asked, time.Since(began))
	return nil, r.Context().Err()
}

func TestHowLongEachQuestionMayTake(t *testing.T) {
	inNoTime(t, func(t *testing.T) {
		s := standin.New()
		a := newAgent(t, s)
		a.link()
		n := &never{}
		a.Through = n
		a.save(aTest("x"), "")       // a save: a minute
		a.save(aTest("x"), "Shop")   // which apps there are
		_, _ = a.Unlink(t.Context()) // ending the link
		if want := []time.Duration{time.Minute, 15 * time.Second, 15 * time.Second}; !slices.Equal(n.asked, want) {
			t.Errorf("%v, want %v", n.asked, want)
		}
	})
}

// A call the AI tool takes back stops, and the link is whole: what was being asked of the sign-in server is heard out.
func TestACallTakenBack(t *testing.T) {
	inNoTime(t, func(t *testing.T) {
		s := standin.New()
		a := newAgent(t, s)
		a.save(aTest("x"), "")
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		time.AfterFunc(7*time.Second, stop)
		if got, failed := a.Save(ctx, aTest("x"), ""); !failed || got != "The save was stopped before it was done. Ask again: it will not be saved twice." {
			t.Errorf("%s", got)
		}
		s.Connect()
		ctx, stopped := context.WithCancel(t.Context())
		defer stopped()
		a.Through = stops{s, stopped}
		_, _ = a.Save(ctx, aTest("x"), "")
		if a.file().Refresh == "" || s.Live() != 1 {
			t.Error("a connection was lost with the call")
		}
		a.Through = s
		if got, failed := a.save(aTest("x"), ""); failed || s.Tests() != 1 {
			t.Errorf("after that: %s", got)
		}
	})
}

// stops takes the call back while the sign-in server answers.
type stops struct {
	s    *standin.Server
	stop func()
}

func (w stops) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/oauth/token") {
		w.stop()
	}
	return w.s.RoundTrip(r)
}

// What is sent has the fields the door takes, and no other: the stand-in refuses a field it does not know, as the door does.
func TestWhatIsSent(t *testing.T) {
	s := standin.New()
	a := newAgent(t, s)
	a.link()
	a.save(aTest("x"), "")
	sent := s.Requests("/api/agent/saved-sessions")[0]
	id, _ := operations(t, s)
	want := `{"operationId":"` + id[0] + `","packageId":"com.example.shop","platform":"Android","name":"x","agentVersion":"9.9.9","steps":[` +
		`{"order":1,"number":3,"kind":"click","instruction":"Tap the Sign in button","selector":"//*[@text='Sign in']"},` +
		`{"order":2,"number":5,"kind":"type","instruction":"Type ada into the Email field","selector":"//*[@hint='Email']","value":"ada"}]}`
	var got, wanted any
	if json.Unmarshal([]byte(sent.Body), &got) != nil || json.Unmarshal([]byte(want), &wanted) != nil || fmt.Sprint(got) != fmt.Sprint(wanted) {
		t.Errorf("sent\n%s\nwant\n%s", sent.Body, want)
	}
}
