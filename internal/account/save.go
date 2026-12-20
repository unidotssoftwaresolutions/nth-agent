package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"uuid"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── SAVING A TEST ────────────────────────────────────────────────────────────────────────────────────────────────────

// saving is one save: its operation id, which makes sending it again safe, and where NthCase last said it stands.
//
// THE SAME TEST IS THE SAME SAVE for as long as this agent runs: a lost answer, a person who comes back with a login or credits, and an AI tool
// that asks twice all end in one test. Another name, step, check, login or app is another save. IT IS KEPT IN MEMORY ONLY: the steps are too, so
// an agent that was started again has nothing left to send a second time.
type saving struct{ operation, state string }

// The states NthCase gives a saved test. One that is not ready is sent again, which prepares it if nothing has; the others are only read.
const notReady = "notReady"

// Save saves the test, or says what has to happen first. which is the person's answer to which of several apps it is, "" when nobody asked.
// The words are for the person, and failed is whether the AI tool should take them as a refusal.
func (a *Account) Save(ctx context.Context, test teststeps.Save, which string) (words string, failed bool) {
	words, err := a.save(ctx, test, which)
	var t trouble
	switch {
	case err == nil:
		return words, false
	case errors.As(err, &t):
		return t.words, !t.waits
	}
	return "The save was stopped before it was done. Ask again: it will not be saved twice.", true // the call was taken back
}

func (a *Account) save(ctx context.Context, test teststeps.Save, which string) (string, error) {
	app := test.PackageID
	var l link
	err := a.locked(ctx, func() (err error) { l, err = a.read(); return err })
	switch {
	case errors.Is(err, errNotLinked) && a.asking == nil:
		return "", a.begin(ctx, app, firstLink)
	case errors.Is(err, errNotLinked):
		l, err = a.finish(ctx, app)
	}
	if err != nil {
		return "", err
	}
	a.asking = nil // another AI tool here may have linked the computer meanwhile
	if err = a.choose(ctx, &l, &test, which); err == nil {
		var words string
		if words, err = a.send(ctx, &l, test); err == nil {
			return words, nil
		}
	}
	if errors.Is(err, errNotLinked) {
		return "", a.begin(ctx, app, afterItEnded)
	}
	return "", err
}

// with asks one of NthCase's addresses for the agent, with the link's token, and renews that once when it has run out.
func (a *Account) with(ctx context.Context, l *link, method, path string, body []byte) (answered, error) {
	kind, within := "", quick
	if body != nil {
		kind, within = "application/json", slow
	}
	got, err := a.ask(ctx, method, path, l.Access, kind, body, within)
	if err != nil || got.status != http.StatusUnauthorized {
		return got, err
	}
	if *l, err = a.renewed(ctx, l.Access); err != nil {
		return answered{}, err
	}
	if got, err = a.ask(ctx, method, path, l.Access, kind, body, within); err == nil && got.status == http.StatusUnauthorized {
		return answered{}, sayf("NthCase did not accept this computer's link just now, so nothing was saved. Ask again in a minute.")
	}
	return got, err
}

// envelope is the shape of every answer but the sign-in server's.
type envelope[T any] struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    string `json:"code"`
	Data    T      `json:"data"`
}

// refusal is NthCase's own sentence for a no. A body that holds none, a gateway's page say, is never shown.
func (a *Account) refusal(got answered, message string) error {
	if said := a.plain(message); said != "" {
		return sayf("%s", said)
	}
	if got.status >= 400 && got.status < 500 {
		return sayf("NthCase did not take this save and did not say why, so nothing was saved. Ask again in a minute.")
	}
	return errUnanswered
}

var idShape = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// choose puts the app the person chose in the test: NthCase asks which by name, and takes an id.
func (a *Account) choose(ctx context.Context, l *link, test *teststeps.Save, which string) error {
	which = strings.TrimSpace(which)
	switch {
	case which == "" || which == test.PackageID:
		return nil
	case idShape.MatchString(which):
		test.AppID, test.PackageID, test.Platform = strings.ToLower(which), "", ""
		return nil
	}
	got, err := a.with(ctx, l, http.MethodGet, "/api/agent/apps", nil)
	if errors.Is(err, errUnanswered) || errors.Is(err, errUnreached) {
		return unreachable
	}
	if err != nil {
		return err
	}
	var read envelope[[]struct{ ID, Name, PackageID, Platform string }]
	if json.Unmarshal(got.body, &read) != nil || !read.Success {
		if err := a.refusal(got, read.Message); !errors.Is(err, errUnanswered) {
			return err
		}
		return notNow(got)
	}
	var names, ids []string
	for _, app := range read.Data {
		if app.PackageID != test.PackageID || !strings.EqualFold(app.Platform, test.Platform) || !idShape.MatchString(app.ID) {
			continue
		}
		names = append(names, a.plain(app.Name))
		if strings.EqualFold(strings.TrimSpace(app.Name), which) {
			ids = append(ids, app.ID)
		}
	}
	switch {
	case len(ids) == 1:
		test.AppID, test.PackageID, test.Platform = ids[0], "", ""
		return nil
	case len(ids) > 1:
		return sayf("%d apps there have that name. Ask the person which one, and give app as its id: %s.", len(ids), strings.Join(ids, " or "))
	case len(names) == 0: // the save itself says how to add it
		return nil
	}
	return sayf("None of the apps for %s there has that name, so nothing was saved. Give app as one of these: %s.", test.PackageID, strings.Join(names, ", "))
}

// send sends the test, or asks where it stands when it is saved already.
func (a *Account) send(ctx context.Context, l *link, test teststeps.Save) (string, error) {
	test.AgentVersion = a.Version
	whole, err := json.Marshal(test)
	if err != nil {
		return "", err
	}
	key := l.ID + string(whole)
	s := a.saves[key]
	if s == nil {
		s = &saving{operation: uuid.NewV4().String()}
		if a.saves == nil {
			a.saves = map[string]*saving{}
		}
		a.saves[key] = s
	}
	const door = "/api/agent/saved-sessions"
	isSaved := s.state != "" && s.state != notReady
	var got answered
	if isSaved {
		got, err = a.with(ctx, l, http.MethodGet, door+"/"+s.operation, nil)
	} else {
		body, _ := json.Marshal(struct {
			OperationID string `json:"operationId"`
			teststeps.Save
		}{s.operation, test})
		got, err = a.with(ctx, l, http.MethodPost, door, body)
	}
	if err == nil {
		var read envelope[struct{ State, Sentence, WorkspaceName string }]
		_ = json.Unmarshal(got.body, &read) // a body that is no envelope has no sentence
		if said := a.plain(read.Data.Sentence); got.status == http.StatusOK && read.Success && said != "" {
			s.state = read.Data.State
			a.called(ctx, l.ID, read.Data.WorkspaceName)
			return said, nil
		}
		if read.Code == "save_not_found" {
			delete(a.saves, key) // it was deleted there, so the next one is a new one
		}
		err = a.refusal(got, read.Message)
	}
	switch {
	case isSaved && (errors.Is(err, errUnanswered) || errors.Is(err, errUnreached)):
		return "", sayf("NthCase did not answer. The test is saved there; ask again in a minute to hear whether it is ready.")
	case errors.Is(err, errUnreached):
		return "", unreachable
	case errors.Is(err, errUnanswered):
		return "", sayf("NthCase did not answer, so it is not known whether the test was saved. Ask again in a minute: it will not be saved twice.")
	}
	return "", err
}
