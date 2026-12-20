package account

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
)

// Unlinked is what became of the link.
type Unlinked struct {
	Was       bool   // there was one
	Workspace string // its name, "" when no test was saved through it
	Told      bool   // NthCase knows it has ended
}

// Unlink ends this computer's link: NthCase is told, and the file is deleted whether or not it could be. A file others can open, or that holds
// nothing this agent can read, is ended and deleted too: that is what the person is sent here for.
func (a *Account) Unlink(ctx context.Context) (done Unlinked, err error) {
	if _, err := os.Lstat(a.path()); a.Folder == "" || errors.Is(err, fs.ErrNotExist) {
		return done, nil
	}
	err = a.locked(ctx, func() error {
		l, unread := a.parse()
		if errors.Is(unread, fs.ErrNotExist) {
			return nil // another unlink was first
		}
		done.Was, done.Workspace = true, a.plain(l.Workspace)
		done.Told = unread == nil && a.revoke(ctx, l) == nil
		return os.Remove(a.path())
	})
	return done, err
}

func (a *Account) revoke(ctx context.Context, l link) error {
	got, _, err := a.form(ctx, "/oauth/revoke", url.Values{"token": {l.Refresh}})
	if err == nil && got.status != http.StatusOK {
		err = errUnanswered
	}
	return err
}
