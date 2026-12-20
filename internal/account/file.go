package account

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
)

// FileName is the one file the link is kept in, in the agent's own folder.
const FileName = "account.json"

// link is what the file holds.
type link struct {
	Version   int    `json:"version"`
	ID        string `json:"id"`                  // this link's own, made here: another link, perhaps to another workspace, has another
	Workspace string `json:"workspace,omitempty"` // its name, "" when it is not known
	Access    string `json:"accessToken"`
	Refresh   string `json:"refreshToken"`
}

// errNotLinked is a computer with no link.
var errNotLinked = errors.New("this computer is not linked")

func (a *Account) path() string { return filepath.Join(a.Folder, FileName) }

// ONE AGENT AT A TIME READS, RENEWS OR WRITES THE FILE. Several AI tools each start an agent, and they share it. A refresh token works once, and
// a second use ends the link, so whoever renews holds the lock from reading the old one until the new one is on the disk.

// lockWithin is longer than a renewal may take.
const lockWithin = quick + 10*time.Second

func (a *Account) locked(ctx context.Context, work func() error) error {
	if a.Folder == "" {
		return sayf("This account's configuration folder could not be found, so this computer cannot be linked to NthCase. Ask the person to set HOME, then restart the AI tool.")
	}
	if err := os.MkdirAll(a.Folder, 0o700); err != nil {
		return sayf("The agent's folder cannot be used on this computer, so nothing was saved: %s.", a.plain(err.Error()))
	}
	for until := time.Now().Add(lockWithin); ; {
		unlock, err := private.LockFile(filepath.Join(a.Folder, "account.lock"))
		if err == nil {
			defer unlock()
			return work()
		}
		if !errors.Is(err, private.ErrLocked) {
			return sayf("The link to NthCase cannot be used on this computer, so nothing was saved: %s.", a.plain(err.Error()))
		}
		if time.Now().After(until) {
			return sayf("Another AI tool on this computer is renewing the link to NthCase, so nothing was saved. Ask again in a minute.")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// read is the link, or errNotLinked. A FILE THAT ANYONE ELSE CAN OPEN IS NOT USED: whoever could may hold the token too. Callers hold the lock.
func (a *Account) read() (link, error) {
	info, err := os.Lstat(a.path())
	if errors.Is(err, fs.ErrNotExist) {
		return link{}, errNotLinked
	}
	again := "Ask the person to run " + command.Line("mcp unlink") + ", then ask again."
	if err != nil || !info.Mode().IsRegular() {
		return link{}, sayf("The file that links this computer to NthCase cannot be read, so nothing was saved. %s", again)
	}
	if problem := private.Problem(a.path(), info); problem != "" {
		return link{}, sayf("The file that links this computer to NthCase can be opened by others on this computer (%s), so it was not used and nothing was saved. %s", problem, again)
	}
	l, err := a.parse()
	if err != nil {
		return link{}, sayf("The file that links this computer to NthCase cannot be read, so nothing was saved. %s", again)
	}
	return l, nil
}

func (a *Account) parse() (link, error) {
	var l link
	held, err := os.ReadFile(a.path())
	if err != nil {
		return l, err
	}
	if json.Unmarshal(held, &l) != nil || l.Refresh == "" {
		return l, errors.New("it holds no link")
	}
	a.hold(l.Access, l.Refresh)
	return l, nil
}

// write puts the link in the file, whole or not at all: it is written beside it, private before it holds anything, and then takes its place.
// Callers hold the lock.
func (a *Account) write(l link) error {
	l.Version = 1
	held, err := json.Marshal(l)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(a.Folder, FileName+".*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // nothing is there once it has taken its place
	err = private.File(file.Name())
	if err == nil {
		_, err = file.Write(held)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	for tries := 0; ; tries++ { // on Windows another program, a virus scanner say, may hold the old file open for a moment
		if err = os.Rename(file.Name(), a.path()); err == nil || tries == 20 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// keep writes new tokens down BEFORE THEY ARE USED. When they cannot be, they are given back and nothing is left that would end the link
// later, with no word of why.
func (a *Account) keep(ctx context.Context, l link) error {
	err := a.write(l)
	if err == nil {
		return nil
	}
	_ = a.revoke(ctx, l)
	_ = os.Remove(a.path())
	return sayf("The link to NthCase could not be kept on this computer, so it was ended and nothing was saved: %s.", a.plain(err.Error()))
}

// renewed is the link after NthCase refused the access token old: what another agent has written since, or what one refresh brings.
func (a *Account) renewed(ctx context.Context, old string) (l link, err error) {
	err = a.locked(ctx, func() error {
		if l, err = a.read(); err != nil || l.Access != old {
			return err
		}
		got, t, err := a.form(ctx, "/oauth/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {l.Refresh}})
		switch {
		case err != nil: // the old one may be spent: the next refresh then says invalid_grant, and the person links again
			return unreachable
		case got.status == http.StatusOK && t.Access != "" && t.Refresh != "":
			l.Access, l.Refresh = t.Access, t.Refresh
			return a.keep(ctx, l)
		case t.Error == "invalid_grant":
			if err := os.Remove(a.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return sayf("This computer is no longer linked to NthCase, and the file of the old link could not be deleted, so nothing was saved: %s.", a.plain(err.Error()))
			}
			return errNotLinked
		}
		return notNow(got)
	})
	return l, err
}

// called notes the workspace's name, which NthCase says with each saved test too: it may have another one by now, and a link made before NthCase
// said it with the tokens has none.
func (a *Account) called(ctx context.Context, id, workspace string) {
	if workspace = a.plain(workspace); workspace == "" {
		return
	}
	_ = a.locked(ctx, func() error {
		l, err := a.read()
		if err != nil || l.ID != id || l.Workspace == workspace {
			return err
		}
		l.Workspace = workspace
		return a.write(l)
	})
}

func (a *Account) newLink(t tokens) link {
	return link{ID: rand.Text(), Workspace: a.plain(t.Workspace), Access: t.Access, Refresh: t.Refresh}
}

var unreachable = sayf("NthCase could not be reached, so nothing was saved. Check the internet connection, then ask again.")

// notNow is an answer that is neither yes nor a no this agent knows.
func notNow(got answered) error {
	if got.status == http.StatusTooManyRequests && got.wait > 0 {
		return sayf("NthCase asks to wait %s, so nothing was saved. Ask again then.", in(got.wait))
	}
	return sayf("NthCase could not answer just now, so nothing was saved. Ask again in a minute.")
}
