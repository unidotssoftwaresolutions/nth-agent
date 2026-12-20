package simulator

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// ── THE HELPER'S LIFE ON A SIMULATOR ─────────────────────────────────────────────────────────────────────────────────
//
// It is BUILT once for a Mac, by the first call that needs it, and the build outlives that call: it takes up to a minute, and an AI tool waits for
// no answer so long. The call says what is going on, and so does the next one. It is STARTED the same way: a start goes on when its call has
// answered. What a build or a start came to is told once, and then tried again when it is asked for again.
//
// IT IS TAKEN OFF when the simulator is let go (Close). One that a killed agent left there is taken off the first time this one uses the
// simulator (first).

const (
	// buildWait is how long a call waits for a build before it says what is going on.
	buildWait = 25 * time.Second
	// readyWait is how long a call waits in all for a helper that answers. It stays under drive.AnswerWithin, so that the screen can be read
	// after it and the whole call still ends before an AI tool gives it up.
	readyWait = 40 * time.Second
	// buildWithin bounds a build, which a busy Mac may take minutes for.
	buildWithin = 10 * time.Minute
)

// job is work that outlives the call it was begun in. err is read once done is closed.
type job struct {
	done chan struct{}
	err  error
}

// until waits for the job as long as the context and the limit allow, and says whether it ended.
func (j *job) until(ctx context.Context, limit time.Time) bool {
	wait := time.NewTimer(time.Until(limit))
	defer wait.Stop()
	select {
	case <-j.done:
		return true
	default:
	}
	select {
	case <-j.done:
		return true
	case <-ctx.Done():
	case <-wait.C:
	}
	return false
}

// build is the build under way, and one is begun when the helper is not built. mine says that it is this call's.
func (d *Driver) build(ctx context.Context) (j *job, mine bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.building != nil {
		select {
		case <-d.building.done:
		default:
			return d.building, false, nil
		}
	}
	if built, err := d.Mac.Built(ctx); built || err != nil {
		return nil, false, err
	}
	building, stop := context.WithTimeout(context.Background(), buildWithin)
	j = &job{done: make(chan struct{})}
	d.building, d.stop = j, stop
	go func() {
		defer close(j.done)
		defer stop()
		if j.err = d.Mac.Build(building); errors.Is(j.err, context.DeadlineExceeded) {
			j.err = &simhelper.BuildFailed{Reason: "it took longer than " + buildWithin.String()}
		}
	}()
	return j, true, nil
}

// hand is one simulator in use.
type hand struct {
	on   *Driver
	sim  simhelper.Simulator
	life context.Context // ends when the simulator is let go
	end  context.CancelFunc

	swept sync.Once
	size  size // of its screen (look.go)

	mu       sync.Mutex
	starting *job // the start under way, or one that ended and nobody was told of
	run      Helper
	session  string // the helper's session, which a touch is sent through
	notice   *drive.Notice
}

// first is done before this agent does anything else with the simulator: A HELPER THAT IS ON IT NOW IS NOBODY'S, since only one program holds a
// simulator and this one has not started any. An agent that was killed left it.
func (h *hand) first(ctx context.Context) {
	h.swept.Do(func() {
		_, _ = drive.Timed(ctx, "leftover", func() (string, error) {
			_, err := h.on.Mac.Sweep(ctx, h.sim)
			return "", err
		})
	})
}

// ready is the helper, started. It is built and started first when it has to be, as far as this call's time goes.
func (h *hand) ready(ctx context.Context) (Helper, error) {
	began := time.Now()
	h.first(ctx)
	h.mu.Lock()
	if h.run != nil {
		select {
		case <-h.run.Died(): // the person closed it, or Xcode ran a test there
			h.run = nil
		default:
			defer h.mu.Unlock()
			return h.run, nil
		}
	}
	h.mu.Unlock()

	building, mine, err := h.on.build(ctx)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	if h.starting == nil {
		h.starting = h.start(building)
	}
	starting := h.starting
	h.mu.Unlock()
	_, _ = drive.Timed(ctx, "helper", func() (string, error) {
		if building == nil || building.until(ctx, began.Add(buildWait)) {
			starting.until(ctx, began.Add(readyWait))
		}
		return "", nil
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	select {
	case <-starting.done:
		h.mu.Lock()
		defer h.mu.Unlock()
		h.starting = nil
		return h.run, starting.err
	default:
	}
	if building != nil {
		select {
		case <-building.done:
		default:
			if mine {
				return nil, drive.Sayf("Getting ready: a small helper app is being built with your Xcode and put on %s. This takes about a minute, once. Then ask again.", h.sim.Name)
			}
			return nil, drive.Sayf("Still building the helper app. Ask again in half a minute.")
		}
	}
	return nil, drive.Sayf("The helper app is still starting on %s. Ask again in half a minute.", h.sim.Name)
}

// start starts the helper once building, when there is one, is done.
func (h *hand) start(building *job) *job {
	j := &job{done: make(chan struct{})}
	go func() {
		defer close(j.done)
		if building != nil {
			select {
			case <-building.done:
			case <-h.life.Done():
				j.err = h.life.Err()
				return
			}
			if j.err = building.err; j.err != nil {
				return
			}
		}
		run, err := h.on.Mac.Start(h.life, h.sim)
		session := ""
		if err == nil {
			session, err = h.quicken(run)
			if err != nil {
				_ = run.LetGo(h.life)
			}
		}
		if err != nil {
			if still, asked := h.on.StillHere(h.life, h.sim.UDID); asked == nil && !still {
				err = drive.ErrGone
			}
			j.err = err
			return
		}
		notice := &drive.Notice{What: "Starting the helper sent the simulator to its Home Screen.", App: h.stillRunning()}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.run, h.session, h.notice = run, session, notice
	}()
	return j
}

// stillRunning is the name of the app the person installed that runs, when it is exactly one.
func (h *hand) stillRunning() string {
	apps, err := h.Apps(h.life)
	if err != nil {
		return ""
	}
	running, err := h.processes(h.life)
	if err != nil {
		return ""
	}
	name := ""
	for _, app := range apps {
		if _, runs := running[app.ID]; !runs || !app.Installed {
			continue
		}
		if name != "" {
			return ""
		}
		if name = app.Name; name == "" {
			name = app.ID
		}
	}
	return name
}

func (h *hand) Notice() *drive.Notice {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := h.notice
	h.notice = nil
	return n
}

// Close ends the helper and takes it off the simulator. A build goes on: it is the Mac's, and the next use needs it.
func (h *hand) Close() {
	h.end()
	h.mu.Lock()
	starting := h.starting
	h.mu.Unlock()
	if starting != nil {
		<-starting.done
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run != nil {
		_ = h.run.LetGo(context.Background()) // which has a time limit of its own
		h.run = nil
	}
}
