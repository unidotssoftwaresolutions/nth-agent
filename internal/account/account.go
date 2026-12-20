// Package account is this computer's link to a person's NthCase workspace, and the one thing it is for: saving a test an AI tool made on
// their phone (save_test, internal/drive). It asks NthCase something only while it is called; nothing here runs in the background.
//
//   - signin.go links the computer: the person opens a link and compares a short code (RFC 8628). No port is opened, and nobody pastes a secret.
//   - file.go keeps the link in one file that only this account can open, and renews it under a lock, one agent at a time.
//   - save.go sends a test, and shows what NthCase says as it is.
//   - unlink.go ends the link.
//
// THE TOKEN, THE REFRESH TOKEN AND THE DEVICE CODE are in no answer, no log line and no error: they travel in a header or a form's body, never
// in an address, and a sentence from NthCase that held one is shown without it.
package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// WHERE IT GOES, AND AS WHOM, ARE CONSTANTS. No option, variable or file changes them: a token is sent to this address alone.
const (
	address  = "https://api.nthcase.com"
	clientID = "gpc_nthcase_agent" // public, as every program's that runs on a person's computer is
	website  = "https://nthcase.com/"
)

// Account is the link, as one agent uses it. One call at a time.
type Account struct {
	Folder  string // the agent's own folder; "" when it could not be found
	Version string // this agent's

	// Through is how a request travels: nil is the system's own way, its proxy settings included. A TEST SEAM: the stand-in NthCase of the
	// tests is reached through it, and a census holds that nothing else sets it (cmd/nth-agent).
	Through http.RoundTripper

	asking *signIn            // a link the person was given and has not finished. In memory only
	news   string             // that the computer was connected, and to what, until an answer has said so
	saves  map[string]*saving // what was sent by this agent, by what it was
	apps   map[string][]app   // the apps NthCase last asked to choose between, by what it was asked (offeredFor)
	held   []string           // every token and device code this agent has held, so no sentence shows one
}

// How long each question may take. A save waits for its test to be prepared; the others are answered at once.
const (
	quick = 15 * time.Second
	slow  = 60 * time.Second
)

// mostRead bounds an answer.
const mostRead = 1 << 20

// answered is what came back.
type answered struct {
	status int
	body   []byte
	wait   time.Duration // Retry-After; 0 when it said none
}

// errUnreached is a request that never left this computer; errUnanswered is one that may have arrived, and whose answer did not.
var (
	errUnreached  = errors.New("NthCase could not be reached")
	errUnanswered = errors.New("NthCase did not answer")
)

// ask sends one request. NO ERROR OF IT HOLDS WHAT WAS SENT: it is one of the two above. A redirect is an answer like any other, never followed:
// NthCase's API sends none, and following one could carry the token somewhere else.
func (a *Account) ask(ctx context.Context, method, path, token, kind string, body []byte, within time.Duration) (answered, error) {
	ctx, stop := context.WithTimeout(ctx, within)
	defer stop()
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	request, err := http.NewRequestWithContext(ctx, method, address+path, strings.NewReader(string(body)))
	if err != nil {
		return answered{}, errUnreached
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "nth-agent/"+a.Version)
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Transport: a.Through, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client.Transport == nil {
		client.Transport = direct
	}
	defer client.CloseIdleConnections() // nothing stays open between two calls
	lost := func() (answered, error) {
		if connected.Load() {
			return answered{}, errUnanswered
		}
		return answered{}, errUnreached
	}
	response, err := client.Do(request)
	if err != nil {
		return lost()
	}
	defer response.Body.Close()
	read, err := io.ReadAll(io.LimitReader(response.Body, mostRead))
	if err != nil {
		return lost()
	}
	got := answered{status: response.StatusCode, body: read}
	if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 {
		got.wait = time.Duration(min(seconds, 24*60*60)) * time.Second
	}
	return got, nil
}

// direct is Go's own transport, with the proxy this computer is set to use.
var direct = http.DefaultTransport.(*http.Transport).Clone()

const asForm = "application/x-www-form-urlencoded"

// tokens is what the sign-in server answers.
type tokens struct {
	Access          string `json:"access_token"`
	Refresh         string `json:"refresh_token"`
	Error           string `json:"error"`
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri_complete"`
	Interval        int    `json:"interval"`
	Workspace       string `json:"workspace_name"` // beside the tokens a device code brings, never beside a refresh's. "" when NthCase did not say
}

// form asks the sign-in server. IT IS NOT STOPPED HALFWAY when the AI tool takes its call back: an answer that brings new tokens comes once, and
// the old ones are spent by then.
func (a *Account) form(ctx context.Context, path string, fields url.Values) (answered, tokens, error) {
	fields.Set("client_id", clientID)
	got, err := a.ask(context.WithoutCancel(ctx), http.MethodPost, path, "", asForm, []byte(fields.Encode()), quick)
	var t tokens
	if err == nil {
		_ = json.Unmarshal(got.body, &t) // what is not JSON has no field, and is judged by that
		a.hold(t.Access, t.Refresh, t.DeviceCode)
	}
	return got, t, err
}

func (a *Account) hold(secrets ...string) {
	for _, s := range secrets {
		if len(s) >= 8 && !slices.Contains(a.held, s) {
			a.held = append(a.held, s)
		}
	}
}

// trouble is a save that did not happen, in the words the AI tool is given. One that only waits for the person is no failure: there is nothing
// for the AI tool to try again.
type trouble struct {
	words string
	waits bool
}

func (t trouble) Error() string { return t.words }

func sayf(format string, a ...any) error { return trouble{words: fmt.Sprintf(format, a...)} }

func waitsf(format string, a ...any) error {
	return trouble{words: fmt.Sprintf(format, a...), waits: true}
}

// in says a wait as a person does.
func in(wait time.Duration) string {
	if seconds := int((wait + time.Second - 1) / time.Second); seconds < 90 {
		return counted(max(seconds, 1), "second")
	}
	return counted(int((wait+time.Minute-1)/time.Minute), "minute")
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
