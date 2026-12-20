package drive

import (
	"context"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
)

// ── WHERE AN ACTION'S TIME GOES ──────────────────────────────────────────────────────────────────────────────────────
//
// Each question asked of a phone in a call is kept in the session log with how long it took, for whoever looks into a slow phone. The AI tool is
// told none of it. It holds times and the agent's own names for its own questions, and nothing the phone said.

// stopwatch gathers the questions of one call.
type stopwatch struct {
	mu    sync.Mutex
	asked []took
}

// took is one question.
type took struct {
	what         string
	began, ended time.Time
}

type stopwatchKey struct{}

func timing(ctx context.Context, w *stopwatch) context.Context {
	return context.WithValue(ctx, stopwatchKey{}, w)
}

// keep adds a question to the call it was asked in; one asked outside a call is not kept.
func keep(ctx context.Context, t took) {
	w, _ := ctx.Value(stopwatchKey{}).(*stopwatch)
	if w == nil || t.what == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, t)
}

// timed runs one question, and keeps how long it took under the name what. It gives back what ask gave. A question that was cut short,
// because what it was asked for was known by then, is not kept.
func timed(ctx context.Context, what string, ask func() (string, error)) (string, error) {
	t := took{what: what, began: time.Now()}
	out, err := ask()
	if t.ended = time.Now(); ctx.Err() == nil {
		keep(ctx, t)
	}
	return out, err
}

// Timed is timed, for a driver in a package of its own.
func Timed(ctx context.Context, what string, ask func() (string, error)) (string, error) {
	return timed(ctx, what, ask)
}

// entriesMost bounds what one call keeps.
const entriesMost = 24

// since is what was gathered, in milliseconds after began. Questions of a kind that were under way together are one entry.
func (w *stopwatch) since(began time.Time) []sessionlog.Asked {
	w.mu.Lock()
	defer w.mu.Unlock()
	type group struct {
		took
		times int
		each  time.Duration
	}
	var groups []*group
	last := map[string]*group{}
	for _, t := range w.asked { // in the order they ended
		g := last[t.what]
		if g == nil || t.began.After(g.ended) {
			g = &group{took: t}
			last[t.what], groups = g, append(groups, g)
		}
		if t.began.Before(g.began) {
			g.began = t.began
		}
		g.ended = t.ended
		g.times++
		g.each += t.ended.Sub(t.began)
	}
	var kept []sessionlog.Asked
	for _, g := range groups[:min(len(groups), entriesMost)] {
		e := sessionlog.Asked{What: g.what, At: g.began.Sub(began).Milliseconds(), TookMs: g.ended.Sub(g.began).Milliseconds()}
		if g.times > 1 {
			e.Times, e.EachMs = g.times, (g.each / time.Duration(g.times)).Milliseconds()
		}
		kept = append(kept, e)
	}
	return kept
}
