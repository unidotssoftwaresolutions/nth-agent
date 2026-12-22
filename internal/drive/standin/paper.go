// Package standin is a stand-in platform for tests: a telephone drawn on paper, which lives in memory and is no Android. It shows that the
// tools of `mcp` need nothing of a phone but what drive.Driver says. No program a person runs holds it; the tests beside drive.Driver see to it.
package standin

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

const (
	// Name is the platform's.
	Name = "Paper"
	// ID is the telephone's, and App that of the one app a person put on it.
	ID  = "PAPER-1"
	App = "com.example.diary"
	// The screen's size.
	width, height = 400, 800
)

// Paper is the platform, and its one telephone.
type Paper struct {
	mu    sync.Mutex
	state string // why it cannot be used, "" when it can
	gone  bool
	page  string // "desk", or a page of the app: "cover" or "inside"
	typed string
	did   []drive.Act
}

// New is a telephone that is ready, with no app open.
func New() *Paper { return &Paper{page: "desk"} }

// Be changes the telephone: the state it cannot be used in, and whether it was taken away.
func (p *Paper) Be(state string, gone bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state, p.gone = state, gone
}

// Turn opens another page, as if the telephone did it by itself.
func (p *Paper) Turn(page string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.page = page
}

// Did is every act it was given.
func (p *Paper) Did() []drive.Act {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.did)
}

// ── drive.Driver ─────────────────────────────────────────────────────────────────────────────────────────────────────

func (p *Paper) Platform() string { return Name }

func (p *Paper) Words(string) drive.Words {
	return drive.Words{AppID: "page name", Program: "the drawer", NoDevice: "No telephone was drawn. Draw one, then ask again.",
		NotFound: "Draw it again, then ask again.", Kind: drive.Phones}
}

func (p *Paper) Devices(context.Context) (inventory.Outcome, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.gone:
		return inventory.Answered("paper", nil, nil), nil
	case p.state != "":
		return inventory.Answered("paper", nil, []inventory.Unusable{{ID: ID, State: p.state}}), nil
	}
	return inventory.Answered("paper", []inventory.Offerable{{ID: ID, Model: "Paper One", OsVersion: "7"}}, nil), nil
}

func (p *Paper) StillHere(_ context.Context, id string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return id == ID && !p.gone && p.state == "", nil
}

func (p *Paper) Unusable(u inventory.Unusable) (string, bool) {
	return u.ID + ": cannot be used yet. It is " + u.State + ". Dry it, then ask again.", true
}

func (p *Paper) Owns(id string) bool { return strings.HasPrefix(id, "PAPER-") }

func (p *Paper) IDOf(name string) string { return name } // whose id says nothing about a person

func (p *Paper) Hide(text string) string { return text }

func (p *Paper) Logged(o inventory.Offerable) sessionlog.Device {
	return sessionlog.Device{ID: o.ID, Name: o.Name()}
}

func (p *Paper) Open(inventory.Offerable) drive.Device { return hand{p} }

func (p *Paper) IsApp(app string) bool { return strings.HasPrefix(app, "com.") }

func (p *Paper) Installable(_, path string) (fs.FileInfo, error) {
	return drive.InstallableFile(path, ".pages")
}

func (p *Paper) Untypable(text string) rune {
	if strings.ContainsRune(text, '€') {
		return '€'
	}
	return 0
}

var errTorn = errors.New("the page was torn out")

func (p *Paper) Explain(_ string, err error) error {
	if errors.Is(err, errTorn) {
		return drive.ErrGone
	}
	return nil
}

// ── drive.Device ─────────────────────────────────────────────────────────────────────────────────────────────────────

type hand struct{ on *Paper }

// The pages, in the form the rest of the agent reads a screen.
func (p *Paper) drawn() string {
	line := func(class, name, text, more string, top int) string {
		return fmt.Sprintf(`<node class="%s" content-desc="%s" text="%s" package="%s" enabled="true" clickable="true" %s bounds="[20,%d][380,%d]"/>`, class, name, text, p.app(), more, top, top+60)
	}
	body := line("Button", "Diary", "", "", 100)
	switch p.page {
	case "cover":
		body = line("EditText", "Key", strings.Repeat("•", len(p.typed)), `password="true" focused="true"`, 100) + line("Button", "Open", "", "", 200)
	case "inside":
		body = line("Button", "Close", "", "", 100) + line("TextView", "", "Dear diary", "", 200)
	}
	return `<hierarchy rotation="0">` + body + `</hierarchy>`
}

func (p *Paper) app() string {
	if p.page == "desk" {
		return "com.paper.desk"
	}
	return App
}

func (p *Paper) look() (*drive.Look, error) {
	if p.gone {
		return nil, errTorn
	}
	l := &drive.Look{At: time.Now(), Scale: screen.ScaleOf(width, height), App: p.app(), Owner: p.app()}
	l.Tree, l.Why = screen.Parse(p.drawn())
	return l, nil
}

func (h hand) Glimpse(ctx context.Context) (*drive.Look, error) { return h.See(ctx, drive.NeedsFacts) }

func (h hand) See(context.Context, drive.Need) (*drive.Look, error) {
	h.on.mu.Lock()
	defer h.on.mu.Unlock()
	return h.on.look()
}

func (h hand) Do(_ context.Context, _ *drive.Look, act drive.Act, _ bool) (*drive.Look, bool, error) {
	p := h.on
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone {
		return nil, false, errTorn
	}
	p.did = append(p.did, act)
	second := act.Y >= 200 && act.Y <= 260
	switch {
	case act.Deed == drive.DeedLongPress:
		return nil, false, drive.Refused{Said: "paper does not bend"}
	case act.Deed == drive.DeedOpenApp:
		p.page, p.typed = "cover", ""
	case act.Deed == drive.DeedStopApp, act.Deed == drive.DeedKey && act.Button == "home":
		p.page = "desk"
	case act.Deed == drive.DeedType:
		p.typed += act.Text
	case act.Deed == drive.DeedTap && p.page == "cover" && second:
		p.page = "inside"
	case act.Deed == drive.DeedTap && p.page == "inside" && !second:
		p.page = "cover"
	}
	l, err := p.look()
	return l, true, err
}

// Picture is a white sheet.
func (h hand) Picture(context.Context, *drive.Look, bool) (image.Image, bool, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	return img, true, nil
}

func (h hand) InFront(*drive.Look) (what, title string) { return "", "" }
func (h hand) KeyboardOpen(context.Context) bool        { return false }

func (h hand) Apps(context.Context) ([]drive.App, error) {
	return []drive.App{{ID: App, Icon: true, Installed: true}, {ID: "com.paper.desk", Icon: true}}, nil
}

func (h hand) HasIcon(_ context.Context, app string) (bool, error) { return app == App, nil }
func (h hand) AppsChanged()                                        {}

func (h hand) Log(_ context.Context, app string, _ bool, _ int) ([]string, bool, error) {
	return []string{app + " was opened with " + h.on.typed}, true, nil
}

func (h hand) Crashed(context.Context, string, time.Time) string { return "" }
func (h hand) Install(context.Context, string) error             { return nil }
func (h hand) Uninstall(context.Context, string) error           { return nil }
func (h hand) ClearData(context.Context, string) error           { return nil }
func (h hand) Notice() *drive.Notice                             { return nil }
func (h hand) Close()                                            {}
