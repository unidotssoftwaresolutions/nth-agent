// Package standin is a stand-in NthCase for tests: its sign-in for an agent, and the door that saves a test. It keeps the rules the real one
// has: a device code and a refresh token work once, a second use ends the connection, a question that comes too soon is told so, and a code the
// person approved can be collected for an hour after it ran out. No program
// a person runs holds it. It is reached through account.Account's Through, in memory, or over a connection as the http.Handler it is.
package standin

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Host is the one address an agent may ask.
const Host = "api.nthcase.com"

// App is an app of the workspace.
type App struct{ ID, Name, PackageID, Platform string }

// Request is one request that arrived.
type Request struct {
	Method, Path, Token, Body string
	At                        time.Time
}

// Answer is what a script has the server say instead of its own answer.
type Answer struct {
	Status int
	Body   string
	Wait   string // Retry-After
}

// Server is one NthCase with one workspace.
type Server struct {
	Workspace string
	Apps      []App
	Logins    []string // such as Login; each has a username and a password
	Older     bool     // a server that names no workspace beside its tokens, and no ids when it asks which app

	mu       sync.Mutex
	requests []Request
	script   []scripted
	down     bool
	lose     string
	codes    []*code
	grants   []*grant
	saves    map[string]*saved
}

type scripted struct {
	path string
	Answer
}

type code struct {
	device, user  string
	ends, last    time.Time
	every         time.Duration
	grant         *grant
	denied, spent bool
}

// collected is how long after it ran out a code that was approved still brings its tokens.
const collected = time.Hour

type grant struct {
	access, refresh string
	spent           []string
	ended, hasSaved bool
}

type saved struct {
	Name          string
	Steps, Checks int
	State         string
	first         bool
	notMade       []string // the texts of the checks it did not make
}

// New is a server with one app, com.example.shop, and one saved login.
func New() *Server {
	return &Server{Workspace: "Acme", Logins: []string{"Login"}, saves: map[string]*saved{},
		Apps: []App{{"11111111-1111-4111-8111-111111111111", "Shop", "com.example.shop", "Android"}}}
}

// Be changes the server as a test needs it, between two requests.
func (s *Server) Be(change func()) { s.mu.Lock(); defer s.mu.Unlock(); change() }

// Down makes every request fail before it arrives, until it is called with false.
func (s *Server) Down(down bool) { s.Be(func() { s.down = down }) }

// Lose has the next request to path arrive and be done, and its answer lost.
func (s *Server) Lose(path string) { s.Be(func() { s.lose = path }) }

// Say has the next request to path answered so, and not done.
func (s *Server) Say(path string, a Answer) {
	s.Be(func() { s.script = append(s.script, scripted{path, a}) })
}

// Requests is every request that arrived, to path when one is given.
func (s *Server) Requests(path string) (found []Request) {
	s.Be(func() {
		for _, r := range s.requests {
			if path == "" || strings.HasPrefix(r.Path, path) {
				found = append(found, r)
			}
		}
	})
	return found
}

// Connect is the person pressing Connect for the newest code; Cancel is the other button; RunOut is fifteen minutes going by.
func (s *Server) Connect() {
	s.Be(func() { c := s.codes[len(s.codes)-1]; c.grant = &grant{}; s.grants = append(s.grants, c.grant) })
}
func (s *Server) Cancel() { s.Be(func() { s.codes[len(s.codes)-1].denied = true }) }
func (s *Server) RunOut() { s.Be(func() { s.codes[len(s.codes)-1].ends = time.Now() }) }

// Disconnect ends every connection, as Settings > Connected apps does. Expire ends their access tokens alone, as an hour does.
func (s *Server) Disconnect() {
	s.Be(func() {
		for _, g := range s.grants {
			g.ended = true
		}
	})
}
func (s *Server) Expire() {
	s.Be(func() {
		for _, g := range s.grants {
			g.access = "gone"
		}
	})
}

// Live is how many connections have not ended, and have been given to an agent.
func (s *Server) Live() (n int) {
	s.Be(func() {
		for _, g := range s.grants {
			if !g.ended && g.refresh != "" {
				n++
			}
		}
	})
	return n
}

// Tests is how many tests were made.
func (s *Server) Tests() (n int) { s.Be(func() { n = len(s.saves) }); return n }

// Prepared moves every saved test to state.
func (s *Server) Prepared(state string) {
	s.Be(func() {
		for _, one := range s.saves {
			one.State = state
		}
	})
}

// Secrets is every token and device code that was given out.
func (s *Server) Secrets() (all []string) {
	s.Be(func() {
		for _, c := range s.codes {
			all = append(all, c.device)
		}
		for _, g := range s.grants {
			all = append(append(all, g.spent...), g.access, g.refresh)
		}
	})
	return slices.DeleteFunc(all, func(v string) bool { return len(v) < 8 })
}

// RoundTrip is the way to the server without a connection.
func (s *Server) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if r.URL.Scheme != "https" || r.URL.Host != Host {
		panic("an agent asked " + r.URL.Scheme + "://" + r.URL.Host)
	}
	var down, lose bool
	s.Be(func() {
		if down = s.down; !down && s.lose != "" && strings.HasPrefix(r.URL.Path, s.lose) {
			lose, s.lose = true, ""
		}
	})
	if down {
		return nil, errors.New("dial tcp: no route to host")
	}
	if trace := httptrace.ContextClientTrace(r.Context()); trace != nil && trace.GotConn != nil {
		trace.GotConn(httptrace.GotConnInfo{})
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if lose {
		return nil, errors.New("read tcp: connection reset by peer")
	}
	return w.Result(), nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	defer s.mu.Unlock()
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.requests = append(s.requests, Request{r.Method, r.URL.Path, token, string(body), time.Now()})
	for i, one := range s.script {
		if strings.HasPrefix(r.URL.Path, one.path) {
			s.script = slices.Delete(s.script, i, i+1)
			if one.Wait != "" {
				w.Header().Set("Retry-After", one.Wait)
			}
			w.WriteHeader(one.Status)
			_, _ = io.WriteString(w, one.Body)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/oauth/") {
		_ = r.ParseForm()
		status, answer := s.signIn(r)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(answer)
		return
	}
	var g *grant
	for _, one := range s.grants {
		if token != "" && one.access == token && !one.ended {
			g = one
		}
	}
	if g == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	status, answer := s.save(r, g, body)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

type fields = map[string]any

func no(code, words string) (int, fields) {
	return 400, fields{"error": code, "error_description": words}
}

// ── the sign-in ──────────────────────────────────────────────────────────────────────────────────────────────────────

func (s *Server) signIn(r *http.Request) (int, fields) {
	if r.Method != http.MethodPost || r.PostForm.Get("client_id") != "gpc_nthcase_agent" || r.PostForm.Has("client_secret") {
		return no("unauthorized_client", "This client may not sign in with a code.")
	}
	switch r.URL.Path {
	case "/oauth/device_authorization":
		if r.PostForm.Get("scope") != "tests.save" {
			return no("invalid_scope", "The scope offered here is tests.save.")
		}
		user := []string{"KTRW-4820", "MPXD-3175", "HNBC-6941", "WQLF-2058"}[len(s.codes)%4]
		c := &code{device: fmt.Sprintf("PLANTED-device-code-%d", len(s.codes)+1), user: user, ends: time.Now().Add(15 * time.Minute), every: 5 * time.Second}
		s.codes = append(s.codes, c)
		return 200, fields{"device_code": c.device, "user_code": user, "verification_uri": "https://nthcase.com/link",
			"verification_uri_complete": "https://nthcase.com/link?code=" + user, "expires_in": 900, "interval": 5}
	case "/oauth/token":
		if r.PostForm.Get("grant_type") == "refresh_token" {
			return s.refresh(r.PostForm.Get("refresh_token"))
		}
		return s.poll(r.PostForm.Get("device_code"))
	case "/oauth/revoke":
		for _, g := range s.grants {
			if g.refresh == r.PostForm.Get("token") {
				g.ended = true
			}
		}
		return 200, fields{}
	}
	return 404, fields{}
}

func (s *Server) poll(device string) (int, fields) {
	at := slices.IndexFunc(s.codes, func(c *code) bool { return c.device == device })
	if at < 0 {
		return no("invalid_grant", "The device code is not valid.")
	}
	c, now := s.codes[at], time.Now()
	tooSoon := !c.last.IsZero() && now.Sub(c.last) < c.every-time.Second
	c.last = now
	switch {
	case c.spent:
		c.grant.ended = true
		return no("invalid_grant", "The device code was already used; the connection it made is revoked.")
	case c.denied:
		return no("access_denied", "The person cancelled.")
	case c.grant == nil && !c.ends.After(now), !c.ends.Add(collected).After(now):
		return no("expired_token", "The code ran out. Ask for a new one.")
	case c.grant != nil && c.grant.ended:
		return no("access_denied", "The connection was ended.")
	case c.grant == nil && tooSoon:
		c.every += 5 * time.Second
		return no("slow_down", "Too soon. Wait five seconds longer between two requests.")
	case c.grant == nil:
		return no("authorization_pending", "The person has not answered yet.")
	}
	c.spent = true
	answer := s.issue(c.grant)
	if !s.Older {
		answer["workspace_name"] = s.Workspace
	}
	return 200, answer
}

func (s *Server) refresh(token string) (int, fields) {
	for _, g := range s.grants {
		switch {
		case slices.Contains(g.spent, token):
			g.ended = true
			return no("invalid_grant", "The refresh token was already used; the connection is revoked.")
		case g.refresh == token && g.ended:
			return no("invalid_grant", "The connection was revoked.")
		case g.refresh == token:
			g.spent = append(g.spent, token)
			return 200, s.issue(g)
		}
	}
	return no("invalid_grant", "The refresh token is not valid.")
}

func (s *Server) issue(g *grant) fields {
	n := 1
	for _, one := range s.grants {
		n += len(one.spent)
	}
	at := slices.Index(s.grants, g) + 1
	g.access, g.refresh = fmt.Sprintf("gps_PLANTED-access-%d-%d", at, n), fmt.Sprintf("PLANTED-refresh-%d-%d", at, n)
	return fields{"access_token": g.access, "refresh_token": g.refresh, "token_type": "Bearer", "expires_in": 3600, "scope": "tests.save"}
}

// ── the door ─────────────────────────────────────────────────────────────────────────────────────────────────────────

//go:embed testdata/door.json
var door []byte

// Said is one answer of the door, word for word as its report writes it.
type Said struct {
	Name              string
	Status            int
	State, Code, Says string
}

// Door is every answer the door has to a save.
func Door() (all []Said) {
	if err := json.Unmarshal(door, &all); err != nil {
		panic(err)
	}
	return all
}

// Page is where a saved test is, the same for each.
const Page = "https://nthcase.com/scenarios/22222222-2222-4222-8222-222222222222"

// Refused is the envelope of a refusal.
func Refused(code, message string) string {
	b, _ := json.Marshal(fields{"success": false, "message": message, "errors": []string{message}, "code": code, "data": nil})
	return string(b)
}

// NotReady is what the door says of a saved test that is not ready: the first such sentence of its report.
var NotReady = func() string {
	for _, one := range Door() {
		if one.State == "notReady" {
			return one.Says
		}
	}
	panic("the door has no such answer")
}()

// Saved is the envelope of a saved test.
func Saved(state, sentence string) string {
	b, _ := json.Marshal(fields{"success": true, "message": nil, "errors": nil, "code": nil, "data": fields{"state": state, "sentence": sentence, "workspaceName": "Acme",
		"page": Page}})
	return string(b)
}

func refuse(status int, code, format string, a ...any) (int, fields) {
	message := fmt.Sprintf(format, a...)
	return status, fields{"success": false, "message": message, "errors": []string{message}, "code": code}
}

type step struct {
	Order, Number                                                  int
	Kind, Instruction, Selector, Value, Direction, ScrollContainer string
	Secret                                                         bool
}

type sent struct {
	OperationID, PackageID, AppID, Platform, Name, AgentVersion string
	Steps                                                       []step
	Checks                                                      []check
}

type check struct {
	After                  int
	Shows, Check, Selector string
}

// AN ADDRESS ON A CHECK (NthCase, 2026-12-23): the element whose text the check reads. It stands beside an exact text and nothing else, and it
// names no web address and no saved login. Blank is none.
var (
	webAddress = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://|\bwww\.`)
	reference  = regexp.MustCompile(`(?i)\{\{\s*(secret|var|file)\s*:`)
)

// longest is how many characters one step may have, what is checked after it included.
const longest = 12000

// wrongWith is why NthCase takes no such check, "" when it does.
func (c check) wrongWith() string {
	shows, words, selector := strings.TrimSpace(c.Shows), strings.TrimSpace(c.Check), strings.TrimSpace(c.Selector)
	switch {
	case selector == "":
		return ""
	case words != "":
		return "A check in words can't name an element. Send the element with the exact text it shows, or leave it out."
	case shows == "":
		return "A check needs the exact text the screen shows, or words saying what to check."
	case webAddress.MatchString(selector):
		return "A check can't name a web address. The NthCase agent saves what was done on the phone's screen."
	case reference.MatchString(selector):
		return "A check has a {{…}} reference that is not one of the app's saved logins. Use plain text, or name a saved login in a step that types."
	}
	return ""
}

// made says whether NthCase makes the check: an exact text with no word in it is looked for in the element that shows it, and nowhere else.
func (c check) made() bool {
	if strings.TrimSpace(c.Shows) == "" || strings.TrimSpace(c.Selector) != "" {
		return true
	}
	run := 0
	for _, r := range c.Shows {
		if r > 0xFFFF || !unicode.IsLetter(r) {
			run = 0
			continue
		}
		if run++; run == 4 {
			return true
		}
	}
	return false
}

// notMade is NthCase's sentence about the checks it did not make, with a space after it, "" when it made them all.
func notMade(texts []string) string {
	var quoted []string
	for i, one := range texts {
		if i == 3 { // it names three at most, and 40 characters of each
			quoted = append(quoted, fmt.Sprint(len(texts)-3, " more"))
			break
		}
		if r := []rune(one); len(r) > 40 {
			one = string(r[:39]) + "…"
		}
		quoted = append(quoted, `"`+one+`"`)
	}
	const why = "a number or a short word can show up anywhere on a screen."
	switch len(texts) {
	case 0:
		return ""
	case 1:
		return "The check for " + quoted[0] + " was not made: " + why + " To check it, name the element that shows it, or give a longer text. "
	}
	last := len(quoted) - 1
	return "The checks for " + strings.Join(quoted[:last], ", ") + " and " + quoted[last] + " were not made: " + why +
		" To check them, name the element that shows each one, or give longer texts. "
}

func (s *Server) save(r *http.Request, g *grant, body []byte) (int, fields) {
	const at = "/api/agent/saved-sessions"
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/agent/apps":
		list := []fields{}
		for _, a := range s.Apps {
			list = append(list, fields{"id": a.ID, "name": a.Name, "packageId": a.PackageID, "platform": a.Platform})
		}
		return 200, fields{"success": true, "data": list}
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, at+"/"):
		if one := s.saves[strings.TrimPrefix(r.URL.Path, at+"/")]; one != nil {
			return s.stands(one)
		}
		return refuse(404, "save_not_found", "There is no save with that id here.")
	case r.Method != http.MethodPost || r.URL.Path != at:
		return refuse(403, "", "This address is for the NthCase agent.")
	}
	var b sent
	strict := json.NewDecoder(bytes.NewReader(body))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&b); err != nil {
		return refuse(400, "save_refused", "This save carries what can't be saved from the agent (%v). Nothing was saved.", err)
	}
	if one := s.saves[b.OperationID]; one != nil {
		return s.stands(one)
	}
	for i, one := range b.Steps {
		if one.Order != i+1 {
			return refuse(400, "save_refused", "The steps are not numbered 1, 2, 3 in order, so this save can't be read. Update the NthCase agent.")
		}
	}
	for _, one := range b.Checks {
		if wrong := one.wrongWith(); wrong != "" {
			return refuse(400, "save_refused", "%s", wrong)
		}
		if one.After < 1 || one.After > len(b.Steps) || strings.TrimSpace(one.Selector) == "" {
			continue // only the length an address adds is this stand-in's to hold
		}
		at := b.Steps[one.After-1]
		if n := utf8.RuneCountInString(at.Instruction + at.Value + at.Selector + at.ScrollContainer + one.Shows + one.Selector); n > longest {
			return refuse(400, "save_refused", "Step %d has %s characters; a step may have at most 12,000 characters (its instruction, expected result, value, selectors and context together). Shorten it, or split it into more steps.",
				one.After, thousands(n))
		}
	}
	// AS NTHCASE TAKES A PLATFORM (M3 round 5): none is Android's, as every agent before it named one; Android or iOS in any casing; any other is
	// refused in words. The app's id is compared letter by letter, its platform in any casing.
	platform := map[string]string{"": "Android", "android": "Android", "ios": "iOS"}[strings.ToLower(strings.TrimSpace(b.Platform))]
	if platform == "" {
		return refuse(400, "save_refused", "This save names the platform \"%s\". The NthCase agent saves tests of Android and iOS apps.", b.Platform)
	}
	sameID := slices.DeleteFunc(slices.Clone(s.Apps), func(a App) bool { return a.PackageID != b.PackageID })
	found := slices.DeleteFunc(slices.Clone(s.Apps), func(a App) bool {
		return (b.AppID != "" && a.ID != b.AppID) || (b.PackageID != "" && (a.PackageID != b.PackageID || (b.Platform != "" && !strings.EqualFold(a.Platform, platform))))
	})
	names, choices := []string{}, []fields{}
	for _, a := range found {
		names, choices = append(names, a.Name), append(choices, fields{"id": a.ID, "name": a.Name})
	}
	switch {
	case len(found) == 0 && b.AppID != "":
		return refuse(404, "app_not_found", "That app is not in %s.", s.Workspace)
	case len(found) == 0:
		forWhich, link := "", ""
		if len(sameID) > 0 {
			forWhich = " for " + platform
		}
		if platform == "iOS" {
			link = "&platform=ios"
		}
		return refuse(404, "app_not_found", "%s%s is not in %s yet. Add it here, then ask again: https://nthcase.com/add-app?workspace=33333333-3333-4333-8333-333333333333#app=%s%s",
			b.PackageID, forWhich, s.Workspace, b.PackageID, link)
	case len(found) > 1:
		status, answer := refuse(409, "app_ambiguous", "%s has %d apps for %s: %s. Which one?", s.Workspace, len(found), b.PackageID, strings.Join(names, " and "))
		if !s.Older {
			answer["data"] = fields{"apps": choices}
		}
		return status, answer
	}
	has := []string{}
	for _, login := range s.Logins {
		has = append(has, login+" (username, password)")
	}
	for _, one := range b.Steps {
		named, isLogin := strings.CutPrefix(one.Value, "{{secret:")
		login, _, _ := strings.Cut(named, ".")
		switch {
		case !one.Secret && !isLogin:
		case len(s.Logins) == 0:
			return refuse(409, "saved_login_needed", "Step %d typed a secret, and %s has no saved login. Add it here, then ask again. Do not type it in the chat: https://nthcase.com/apps/%s", one.Number, names[0], found[0].ID)
		case one.Secret:
			return refuse(409, "saved_login_needed", "Step %d typed a secret. Which saved login is it? %s has: %s.", one.Number, names[0], strings.Join(has, "; "))
		case !slices.Contains(s.Logins, login):
			return refuse(409, "saved_login_needed", "Step %d names a saved login %s does not have. %s has: %s.", one.Number, names[0], names[0], strings.Join(has, "; "))
		}
	}
	one := &saved{Name: b.Name, Steps: len(b.Steps), State: "ready", first: !g.hasSaved}
	for _, c := range b.Checks {
		if c.made() {
			one.Checks++
		} else {
			one.notMade = append(one.notMade, strings.TrimSpace(c.Shows))
		}
	}
	g.hasSaved = true
	s.saves[b.OperationID] = one
	return s.stands(one)
}

// thousands is a number as NthCase writes it: 12,345.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

func (s *Server) stands(one *saved) (int, fields) {
	count := func(n int, what string) string {
		if n == 1 {
			return "1 " + what
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	begins := "Saved in " + s.Workspace
	if one.first {
		begins = "Connected to " + s.Workspace + ". Saved"
	}
	sentence := ""
	switch {
	case one.State == "preparing":
		sentence = begins + ". It is still being prepared. Open it, or ask again in a minute: " + Page
	case one.State == "notReady":
		sentence = NotReady
	case one.Checks == 0 && one.first:
		sentence = fmt.Sprintf(`%s "%s": %s. It checks nothing yet, so a run shows only that the app did not crash. %sOpen it: %s`, begins, one.Name, count(one.Steps, "step"), notMade(one.notMade), Page)
	case one.Checks == 0:
		sentence = fmt.Sprintf(`%s: %s. It checks nothing yet, so a run shows only that the app did not crash. %sOpen it: %s`, begins, count(one.Steps, "step"), notMade(one.notMade), Page)
	case one.first:
		sentence = fmt.Sprintf(`%s "%s": %s, %s. %sOpen it to run it: %s`, begins, one.Name, count(one.Steps, "step"), count(one.Checks, "check"), notMade(one.notMade), Page)
	default:
		sentence = fmt.Sprintf(`%s: "%s", %s, %s. %sOpen it to run it: %s`, begins, one.Name, count(one.Steps, "step"), count(one.Checks, "check"), notMade(one.notMade), Page)
	}
	return 200, fields{"success": true, "data": fields{"state": one.State, "sentence": sentence, "workspaceName": s.Workspace, "page": Page}}
}
