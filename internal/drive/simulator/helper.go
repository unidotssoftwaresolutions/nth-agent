package simulator

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// ── THE HELPER'S LIFE ON A DEVICE ────────────────────────────────────────────────────────────────────────────────────
//
// On a simulator it is BUILT once for a Mac, by the first call that needs it, and the build outlives that call: it takes up to a minute, and an AI tool waits for
// no answer so long. The call says what is going on, and so does the next one. It is STARTED the same way: a start goes on when its call has
// answered. What a build or a start came to is told once, and then tried again when it is asked for again.
//
// IT IS TAKEN OFF when the simulator is let go (Close). One that a killed agent left there is taken off the first time this one uses the
// simulator (first).
//
// On a real iPhone it is never built here, only started, and it stays there, stopped (phone.go).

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

// hand is one device in use, a simulator or a real iPhone.
type hand struct {
	on   *Driver
	at   kind            // what it is
	name string          // as a person knows it
	life context.Context // ends when the device is let go
	end  context.CancelFunc

	swept  sync.Once
	sizing sync.Mutex
	size   *size // of its screen, nil until it is known (look.go)

	mu       sync.Mutex
	starting *job // the start under way, or one that ended and nobody was told of
	run      Helper
	session  string // the helper's session, which a touch is sent through
	notice   *drive.Notice
}

// kind is WHAT A SIMULATOR AND A REAL IPHONE DO DIFFERENTLY: aSimulator, by simctl (apps.go, touch.go), and anIPhone, by devicectl and the cable
// (phone.go). All else is hand's, once for both.
type kind interface {
	// sweep takes off what a killed agent left there, once, before anything else.
	sweep(ctx context.Context)
	// build is the build a start has to wait for, nil when there is none; mine says that this call began it.
	build(ctx context.Context) (j *job, mine bool, err error)
	start(ctx context.Context) (Helper, error)
	// notStarted is why a start failed, once the device was asked whether it is still there.
	notStarted(ctx context.Context, err error) error
	// started is what the AI tool is told of a start, nil when nothing.
	started(ctx context.Context) *drive.Notice
	// unanswered is why the helper gave no answer, as far as the device knows better than err.
	unanswered(err error) error
	// endsWithin is how soon it is known that the helper's process is gone.
	endsWithin() time.Duration
	// measure is the size of its screen, all 0 when it is not known. last says that it need not be asked again.
	measure(ctx context.Context, run Helper) (s size, last bool)
	// glimpse is what can be told of it with no helper.
	glimpse(ctx context.Context) (*drive.Look, error)
	// apps is every app but the helper.
	apps(ctx context.Context) ([]drive.App, error)
	log(ctx context.Context, app string, onlyErrors bool, most int) (lines []string, running bool, err error)
	// crashed is app's last crash since then, nil when no report of it is kept.
	crashed(ctx context.Context, app string, since time.Time) []string
	open(ctx context.Context, app string) error
	// stop ends app, when it runs.
	stop(ctx context.Context, app string) error
	install(ctx context.Context, path string) error
	uninstall(ctx context.Context, app string) error
	// wake is what is said to a call to turn its screen on.
	wake() string
	close()
}

// aSimulator is one that is open on this Mac.
type aSimulator struct {
	*hand
	sim simhelper.Simulator
}

func (s *aSimulator) build(ctx context.Context) (*job, bool, error) { return s.on.build(ctx) }

func (s *aSimulator) start(ctx context.Context) (Helper, error) { return s.on.Mac.Start(ctx, s.sim) }

func (s *aSimulator) notStarted(ctx context.Context, err error) error {
	if still, asked := s.on.StillHere(ctx, s.sim.UDID); asked == nil && !still {
		return drive.ErrGone
	}
	return err
}

func (s *aSimulator) unanswered(err error) error { return err }

func (s *aSimulator) endsWithin() time.Duration { return 2 * time.Second } // its process is looked at twice a second

func (s *aSimulator) wake() string { return wake }

func (s *aSimulator) close() {}

func (s *aSimulator) sweep(ctx context.Context) {
	_, _ = drive.Timed(ctx, "leftover", func() (string, error) {
		_, err := s.on.Mac.Sweep(ctx, s.sim)
		return "", err
	})
}

// first is done before this agent does anything else with the device: A HELPER THAT IS ON A SIMULATOR NOW IS NOBODY'S, since only one program
// holds a simulator and this one has not started any. An agent that was killed left it.
func (h *hand) first(ctx context.Context) {
	h.swept.Do(func() { h.at.sweep(ctx) })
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

	building, mine, err := h.at.build(ctx)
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
				return nil, drive.Sayf("Getting ready: a small helper app is being built with your Xcode and put on %s. This takes about a minute, once. Then ask again.", h.name)
			}
			return nil, drive.Sayf("Still building the helper app. Ask again in half a minute.")
		}
	}
	return nil, drive.Sayf("The helper app is still starting on %s. Ask again in half a minute.", h.name)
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
		run, err := h.at.start(h.life)
		session := ""
		if err == nil {
			session, err = h.quicken(run)
			if err != nil {
				_ = run.LetGo(h.life)
			}
		}
		if err != nil {
			j.err = h.at.notStarted(h.life, err)
			return
		}
		notice := h.at.started(h.life)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.run, h.session, h.notice = run, session, notice
	}()
	return j
}

func (s *aSimulator) started(ctx context.Context) *drive.Notice {
	return &drive.Notice{What: "Starting the helper sent the simulator to its Home Screen.", App: s.stillRunning(ctx)}
}

// stillRunning is the name of the app the person installed that runs, when it is exactly one.
func (s *aSimulator) stillRunning(ctx context.Context) string {
	apps, err := s.apps(ctx)
	if err != nil {
		return ""
	}
	running, err := s.processes(ctx)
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

// Close ends the helper, and takes it off a simulator. A build goes on: it is the Mac's, and the next use needs it.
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
	h.at.close()
}
