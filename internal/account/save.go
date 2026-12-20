package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/teststeps"
)

// ── SAVING A TEST ────────────────────────────────────────────────────────────────────────────────────────────────────

// saving is one save: its operation id, which makes sending it again safe, and where NthCase last said it stands.
//
// THE SAME TEST IS THE SAME SAVE for as long as this agent runs: a lost answer, a person who comes back with a login or credits, and an AI tool
// that asks twice all end in one test. Another name, step, check, login or app is another save; the app a person says when NthCase asked which is
// not, as nothing was saved by then. IT IS KEPT IN MEMORY ONLY: the steps are too, so an agent that was started again has nothing left to send a
// second time.
type saving struct {
	operation, state string
	which            bool // NthCase's last word was to ask which app it is
}

// app is one of the apps NthCase asks to choose between.
type app struct{ ID, Name string }

// The states NthCase gives a saved test. One that is not ready is sent again, which prepares it if nothing has; the others are only read.
const notReady = "notReady"

// Save saves the test, or says what has to happen first. which is the person's answer to which of several apps it is, "" when nobody asked.
// The words are for the person, and failed is whether the AI tool should take them as a refusal.
func (a *Account) Save(ctx context.Context, test teststeps.Save, which string) (words string, failed bool) {
	words, failed, _ = a.SaveTest(ctx, test, which)
	return words, failed
}

// SaveTest is Save, and says whether NthCase took the test: saved is true once it is in the workspace, whatever is still to happen to it there.
func (a *Account) SaveTest(ctx context.Context, test teststeps.Save, which string) (words string, failed, saved bool) {
	words, err := a.save(ctx, test, which)
	news := a.news
	if ctx.Err() == nil { // an answer to a call that was taken back is heard by nobody
		a.news = ""
	}
	var t trouble
	switch {
	case err == nil:
		return words, false, true // NthCase's own sentence, which names the workspace
	case errors.As(err, &t):
		return strings.TrimSpace(news + " " + t.words), !t.waits, false
	}
	return "The save was stopped before it was done. Ask again: it will not be saved twice.", true, false // the call was taken back
}

func (a *Account) save(ctx context.Context, test teststeps.Save, which string) (string, error) {
	app := appOf(test)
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
	chosen := test
	if err = a.choose(ctx, &l, &chosen, which); err == nil {
		var words string
		if words, err = a.send(ctx, &l, test, chosen); err == nil {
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

// offeredFor is what NthCase was asked when it offered several apps: an app's package in one workspace.
func offeredFor(l *link, test teststeps.Save) string {
	return l.ID + " " + test.Platform + " " + test.PackageID
}

// choose puts the app the person chose in the test: NthCase asks which by name, and takes an id. It says the ids as it asks. When it has not, as
// a server before that does not and as when a name is given before it asked, the workspace's apps are read for them.
func (a *Account) choose(ctx context.Context, l *link, test *teststeps.Save, which string) error {
	which = strings.TrimSpace(which)
	switch {
	case which == "" || which == test.PackageID:
		return nil
	case idShape.MatchString(which):
		test.AppID, test.PackageID, test.Platform = strings.ToLower(which), "", ""
		return nil
	}
	offered := a.apps[offeredFor(l, *test)]
	if len(offered) == 0 {
		var err error
		if offered, err = a.listed(ctx, l, *test); err != nil {
			return err
		}
	}
	var names, ids []string
	for _, one := range offered {
		names = append(names, a.plain(one.Name))
		if strings.EqualFold(strings.TrimSpace(one.Name), which) {
			ids = append(ids, one.ID)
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

// listed is the workspace's apps that a test's package can mean.
func (a *Account) listed(ctx context.Context, l *link, test teststeps.Save) (found []app, err error) {
	got, err := a.with(ctx, l, http.MethodGet, "/api/agent/apps", nil)
	if errors.Is(err, errUnanswered) || errors.Is(err, errUnreached) {
		return nil, unreachable
	}
	if err != nil {
		return nil, err
	}
	var read envelope[[]struct{ ID, Name, PackageID, Platform string }]
	if json.Unmarshal(got.body, &read) != nil || !read.Success {
		if err := a.refusal(got, read.Message); !errors.Is(err, errUnanswered) {
			return nil, err
		}
		return nil, notNow(got)
	}
	for _, one := range read.Data {
		if one.PackageID == test.PackageID && strings.EqualFold(one.Platform, test.Platform) && idShape.MatchString(one.ID) {
			found = append(found, app{one.ID, one.Name})
		}
	}
	return found, nil
}

// savingOf is the save that test is, once the person has chosen its app: chosen is test with that app in it, or the same.
func (a *Account) savingOf(l *link, test, chosen teststeps.Save) (key string, s *saving, err error) {
	whole, err := json.Marshal(chosen)
	if err != nil {
		return "", nil, err
	}
	asked, err := json.Marshal(test)
	if err != nil {
		return "", nil, err
	}
	key = l.ID + string(whole)
	if s = a.saves[key]; s != nil {
		return key, s, nil
	}
	// The answer to which app it is goes with the save that was asked about, under its operation id. A second answer is a save of its own.
	if s = a.saves[l.ID+string(asked)]; s != nil && s.which {
		delete(a.saves, l.ID+string(asked))
	} else {
		s = &saving{operation: uuid.NewV4().String()}
	}
	if a.saves == nil {
		a.saves = map[string]*saving{}
	}
	a.saves[key] = s
	return key, s, nil
}

// send sends the test with the app that was chosen, or asks where it stands when it is saved already.
func (a *Account) send(ctx context.Context, l *link, asked, test teststeps.Save) (string, error) {
	asked.AgentVersion, test.AgentVersion = a.Version, a.Version
	key, s, err := a.savingOf(l, asked, test)
	if err != nil {
		return "", err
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
		s.which = false
		got, err = a.with(ctx, l, http.MethodPost, door, body)
	}
	if err == nil {
		var read envelope[struct {
			State, Sentence, WorkspaceName string
			Apps                           []app
		}]
		_ = json.Unmarshal(got.body, &read) // a body that is no envelope has no sentence
		if said := a.plain(read.Data.Sentence); got.status == http.StatusOK && read.Success && said != "" {
			s.state = read.Data.State
			a.called(ctx, l.ID, read.Data.WorkspaceName)
			return said, nil
		}
		switch read.Code {
		case "save_not_found":
			delete(a.saves, key) // it was deleted there, so the next one is a new one
		case "app_ambiguous":
			s.which = true
			if a.apps == nil {
				a.apps = map[string][]app{}
			}
			a.apps[offeredFor(l, asked)] = slices.DeleteFunc(read.Data.Apps, func(one app) bool { return !idShape.MatchString(one.ID) })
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
