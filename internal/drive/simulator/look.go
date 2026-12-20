package simulator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/screen"
)

// ── WHAT THE HELPER IS ASKED ─────────────────────────────────────────────────────────────────────────────────────────

const (
	// source leaves out the two columns the helper works longest for: whether each element can be seen, and whether a reader for the blind
	// stops at it. Where an element stands says the first (screen.ParseApple).
	source  = "/source?format=xml&excluded_attributes=visible,accessible"
	picture = "/screenshot"
	// answerMost bounds one answer. A picture of the largest iPad is some 15 MB as text.
	answerMost = 128 << 20
	// quickenWithin bounds the two questions a start ends with.
	quickenWithin = 15 * time.Second
)

// ask asks the helper one question, and gives what it answered.
func (h *hand) ask(ctx context.Context, run Helper, what, method, path string, body any) (string, error) {
	return drive.Timed(ctx, what, func() (string, error) {
		ctx, stop := context.WithTimeout(ctx, drive.AnswerWithin)
		defer stop()
		var sent io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				return "", err
			}
			sent = bytes.NewReader(b)
		}
		answer, err := run.Ask(ctx, method, path, sent)
		if err != nil {
			return "", soon(ctx, err)
		}
		defer answer.Body.Close()
		said, err := io.ReadAll(io.LimitReader(answer.Body, answerMost))
		if err != nil {
			return "", soon(ctx, err)
		}
		var held struct {
			Value     json.RawMessage `json:"value"`
			SessionID string          `json:"sessionId"`
		}
		if json.Unmarshal(said, &held) != nil {
			return "", errors.New("the helper app gave an answer that is none")
		}
		if answer.StatusCode != http.StatusOK {
			var why struct{ Message string }
			_ = json.Unmarshal(held.Value, &why)
			return "", drive.Refused{Said: why.Message}
		}
		if path == "/session" {
			return held.SessionID, nil
		}
		var text string
		_ = json.Unmarshal(held.Value, &text) // a source and a picture are text; nothing else that is asked has an answer
		return text, nil
	})
}

// soon is why an answer did not come: its time was up, or err.
func soon(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// quicken turns off the helper's own waiting. It waits for an app to come to rest before each answer, and an app that always moves never does.
func (h *hand) quicken(run Helper) error {
	ctx, stop := context.WithTimeout(h.life, quickenWithin)
	defer stop()
	session, err := h.ask(ctx, run, "", http.MethodPost, "/session", map[string]any{"capabilities": map[string]any{"alwaysMatch": map[string]any{}}})
	if err != nil {
		return err
	}
	_, err = h.ask(ctx, run, "", http.MethodPost, "/session/"+session+"/appium/settings",
		map[string]any{"settings": map[string]any{"waitForIdleTimeout": 0, "animationCoolOffTimeout": 0}})
	return err
}

// size is a simulator's screen in pixels as it stands upright, and how many of them a point is. The simulator is asked once.
type size struct {
	once          sync.Once
	width, height int
	scale         float64
}

func (h *hand) measured(ctx context.Context) *size {
	h.size.once.Do(func() {
		var said [3]float64
		var asked sync.WaitGroup
		for i, name := range []string{"WIDTH", "HEIGHT", "SCALE"} {
			asked.Go(func() {
				text, _ := h.simctl(ctx, "size", "getenv", h.sim.UDID, "SIMULATOR_MAINSCREEN_"+name)
				said[i], _ = strconv.ParseFloat(strings.TrimSpace(text), 64)
			})
		}
		asked.Wait()
		if said[0] >= 1 && said[1] >= 1 && said[2] >= 1 {
			h.size.width, h.size.height, h.size.scale = int(said[0]), int(said[1]), said[2]
		}
	})
	return &h.size
}

// Glimpse asks no helper, so listing the simulators builds and starts none.
func (h *hand) Glimpse(ctx context.Context) (*drive.Look, error) {
	s := h.measured(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return &drive.Look{At: time.Now(), Scale: screen.ScaleOf(s.width, s.height)}, nil
}

// photo is a picture, and a mark that is the same for the same picture.
type photo struct {
	image image.Image
	mark  string
}

func (h *hand) See(ctx context.Context, need drive.Need) (*drive.Look, error) {
	for again := false; ; again = true {
		run, err := h.ready(ctx)
		if err != nil {
			return nil, err
		}
		l, err := h.look(ctx, run, need)
		if err == nil || again || !gone(ctx, run, err) {
			return l, err
		}
	}
}

// gone says whether the helper ended as it was asked. Then another one is started, once.
func gone(ctx context.Context, run Helper, err error) bool {
	var no drive.Refused
	if errors.As(err, &no) || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	select {
	case <-run.Died():
		return true
	case <-ctx.Done():
	case <-time.After(2 * time.Second): // its process is looked at twice a second
	}
	return false
}

// look reads the screen. A picture is taken before the elements when one is wanted: if the one taken after them is the same, they are its.
func (h *hand) look(ctx context.Context, run Helper, need drive.Need) (*drive.Look, error) {
	l := &drive.Look{At: time.Now()}
	if need == drive.NeedsPicture {
		before, err := h.photograph(ctx, run)
		if err != nil {
			return nil, err
		}
		l.Own, l.Shown = before, before.mark
		l.Scale = screen.ScaleOf(before.image.Bounds().Dx(), before.image.Bounds().Dy())
	}
	text, err := h.ask(ctx, run, "source", http.MethodGet, source, nil)
	var no drive.Refused
	if err != nil && !errors.As(err, &no) {
		return nil, err
	}
	s := h.measured(ctx)
	scale := max(s.scale, 1)
	if l.Tree, err = screen.ParseApple(text, scale); err != nil {
		l.Tree, l.Why = nil, drive.ErrBlank
		if l.Scale.Width == 0 {
			l.Scale = screen.ScaleOf(s.width, s.height)
		}
		return l, nil
	}
	l.App = l.Tree.Package()
	l.Owner = l.App
	if whole := l.Tree.Nodes[0].Box; l.Scale.Width == 0 && fills(whole, s) {
		l.Scale = screen.ScaleOf(whole.Width(), whole.Height())
		return l, nil
	}
	// The app is not as large as the screen, or the screen not as it was sold (a larger text setting): a picture says how large it is.
	shot, _ := l.Own.(photo)
	if shot.image == nil {
		if shot, err = h.photograph(ctx, run); err != nil {
			return nil, err
		}
	}
	width, height := shot.image.Bounds().Dx(), shot.image.Bounds().Dy()
	l.Scale = screen.ScaleOf(width, height)
	if whole := l.Tree.Nodes[0].Box; !whole.Empty() {
		across, down := float64(width)/float64(whole.Width()), float64(height)/float64(whole.Height())
		if ratio := across / down; ratio > 0.99 && ratio < 1.01 && (across > 1.01 || across < 0.99) {
			if tree, err := screen.ParseApple(text, scale*across); err == nil {
				l.Tree = tree
			}
		}
	}
	return l, nil
}

// fills says whether the app is as large as the screen, however that is turned.
func fills(app screen.Box, s *size) bool {
	near := func(a, b int) bool { return a-b <= 3 && b-a <= 3 }
	return s.width > 0 && (near(app.Width(), s.width) && near(app.Height(), s.height) || near(app.Width(), s.height) && near(app.Height(), s.width))
}

func (h *hand) photograph(ctx context.Context, run Helper) (photo, error) {
	text, err := h.ask(ctx, run, "picture", http.MethodGet, picture, nil)
	if err != nil {
		return photo{}, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, text))
	if err != nil {
		return photo{}, errNoPicture
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return photo{}, errNoPicture
	}
	sum := sha256.Sum256(data)
	return photo{img, string(sum[:])}, nil
}

var errNoPicture = errors.New("the simulator gave no picture of its screen")

// Picture is the screen as it is now. It is proven when nothing changed since the one taken before the elements were read.
func (h *hand) Picture(ctx context.Context, l *drive.Look, again bool) (image.Image, bool, error) {
	if again {
		return nil, false, nil // a screen that moves is read again instead
	}
	run, err := h.ready(ctx)
	if err != nil {
		return nil, false, err
	}
	now, err := h.photograph(ctx, run)
	if err != nil {
		return nil, false, err
	}
	return now.image, now.mark == l.Shown, nil
}

// springboard is the app whose screen is the Home Screen, and what iOS itself shows.
const springboard = "com.apple.springboard"

// InFront: a question of iOS's own stands on the springboard, and an app's own alert on the app.
func (h *hand) InFront(l *drive.Look) (what, title string) {
	if l.Tree == nil || l.App != springboard {
		return "", ""
	}
	for _, n := range l.Tree.Nodes {
		if n.Class == "XCUIElementTypeAlert" {
			return "iOS is asking the person something", n.OwnName()
		}
	}
	return "", ""
}

// KeyboardOpen is asked when a picture could show a password nothing could be painted over. The helper's pictures show none.
func (h *hand) KeyboardOpen(context.Context) bool { return false }

func (h *hand) Do(context.Context, *drive.Look, drive.Act, bool) (*drive.Look, bool, error) {
	return nil, false, drive.Sayf(lookOnly)
}
