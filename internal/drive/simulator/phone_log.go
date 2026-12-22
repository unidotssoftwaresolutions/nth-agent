package simulator

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── AN IPHONE'S LOG AND ITS CRASHES ──────────────────────────────────────────────────────────────────────────────────
//
// A simulator's log can be read afterwards. A real iPhone's is heard while it is written, or never. So an app is listened to from the moment
// the AI tool opens it.
//
// ONLY THAT APP'S OWN PROCESS IS HEARD, and what is heard stays in this program's memory, the last of it alone, until the phone is let go.
// Nothing of it is written to a disk. The keyboard is another process, so what is typed is not in it; what the app itself wrote of a secret is
// masked where the lines are told, as on a simulator.
//
// ONLY A CRASH OF AN APP THE AI TOOL OPENED IS READ, and only one from after it was opened: two apps can have programs of one name, and the
// report of the other one is not ours to open.

const (
	earsMost    = 4       // apps listened to at once: the last ones opened
	heardMost   = 2000    // lines of one app
	heardBytes  = 1 << 20 // and what they may take
	oneLineMost = 16 << 10
	listenAgain = 2 * time.Second
	// crashWait: iOS writes a report some seconds after the crash.
	crashWait  = 4 * time.Second
	crashEvery = 500 * time.Millisecond
	crashReads = 3 // reports read for one question
)

// anOpened is an app the AI tool opened.
type anOpened struct {
	program string
	old     map[string]bool // the names of the reports of such a program from before
	looked  chan struct{}   // closed once old is there
	unsure  bool            // it could not be asked, so no report is known to be new
}

// ear listens to one process.
type ear struct {
	app  string
	pid  int
	stop context.CancelFunc

	mu    sync.Mutex
	lines []heard
	size  int
	deaf  bool // the phone gave no log when it was last asked for it
}

type heard struct {
	words string
	wrong bool
}

func (e *ear) hear(l ios.Line) {
	if strings.HasPrefix(l.Subsystem, "com.apple.") || strings.TrimSpace(l.Words) == "" { // as on a simulator
		return
	}
	words := logLine(l.At.Local().Format("15:04:05"), l.Wrong, l.Category, l.Words)
	words = strings.Clone(words[:min(len(words), oneLineMost)]) // far more than is ever told of a line, so no secret is cut in half where it shows
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deaf = false
	e.lines, e.size = append(e.lines, heard{words, l.Wrong != ""}), e.size+len(words)
	drop := 0
	for ; len(e.lines)-drop > heardMost || e.size > heardBytes; drop++ {
		e.size -= len(e.lines[drop].words)
	}
	e.lines = slices.Delete(e.lines, 0, drop)
}

// remember keeps which program app is, and which reports of it are old.
func (p *anIPhone) remember(app, program string) {
	p.apart.Lock()
	defer p.apart.Unlock()
	if was := p.opened[app]; was != nil && was.program == program {
		return
	}
	if p.opened == nil {
		p.opened = map[string]*anOpened{}
	}
	o := &anOpened{program: program, old: map[string]bool{}, looked: make(chan struct{})}
	p.opened[app] = o
	go func() {
		defer close(o.looked)
		names, err := p.reports(p.life, program)
		o.unsure = err != nil
		for _, name := range names {
			o.old[name] = true
		}
	}()
}

func (p *anIPhone) reports(ctx context.Context, program string) (names []string, err error) {
	err = p.asked(ctx, "crashes", func(ctx context.Context, run wda.Runner) (err error) {
		names, err = wda.Reports(ctx, run, p.phone.UDID, program)
		return err
	})
	return names, err
}

// listen hears app from now on, unless it is heard already.
func (p *anIPhone) listen(app string, pid int) {
	p.apart.Lock()
	defer p.apart.Unlock()
	if at := slices.IndexFunc(p.ears, func(e *ear) bool { return e.app == app }); at >= 0 {
		if p.ears[at].pid == pid {
			return
		}
		p.ears[at].stop() // it was started again, and is another process
		p.ears = slices.Delete(p.ears, at, at+1)
	}
	if len(p.ears) == earsMost {
		p.ears[0].stop()
		p.ears = slices.Delete(p.ears, 0, 1)
	}
	ctx, stop := context.WithCancel(p.life)
	e := &ear{app: app, pid: pid, stop: stop}
	p.ears = append(p.ears, e)
	go p.hearAll(ctx, e)
}

// hearAll listens until ctx ends or the process does. A cable that comes out ends the listening and not the app, so it is taken up again when
// the cable is back. THE PROCESS IS LOOKED FOR FIRST THEN: its number may be another app's by now.
func (p *anIPhone) hearAll(ctx context.Context, e *ear) {
	for {
		_ = p.on.IPhones.ListenTo(ctx, p.phone.UDID, e.pid, e.hear)
		e.mu.Lock()
		e.deaf = true
		e.mu.Unlock()
		for again := false; !again; {
			select {
			case <-ctx.Done():
				return
			case <-time.After(listenAgain):
			}
			if p.away() != nil {
				continue
			}
			pid := 0
			err := p.asked(ctx, "app", func(ctx context.Context, run wda.Runner) (err error) {
				_, pid, err = p.where(ctx, run, e.app)
				return err
			})
			if err == nil && pid != e.pid {
				return
			}
			again = err == nil
		}
	}
}

// log is what was heard of app since the AI tool opened it.
func (p *anIPhone) log(ctx context.Context, app string, onlyErrors bool, most int) (lines []string, running bool, err error) {
	pid := 0
	if err = p.asked(ctx, "app", func(ctx context.Context, run wda.Runner) (err error) {
		_, pid, err = p.where(ctx, run, app)
		return err
	}); err != nil {
		return nil, false, err
	}
	p.apart.Lock()
	opened := p.opened[app] != nil
	p.apart.Unlock()
	switch {
	case !opened && pid == 0:
		return nil, false, drive.Sayf(notOpened, app, p.name)
	case !opened:
		return nil, false, drive.Sayf(notHeard, p.name, app)
	case pid == 0:
		return p.crashed(ctx, app, time.Time{}), false, nil
	}
	p.listen(app, pid) // it may have been started again by itself, or by the person
	p.apart.Lock()
	var e *ear
	if at := slices.IndexFunc(p.ears, func(e *ear) bool { return e.app == app }); at >= 0 {
		e = p.ears[at]
	}
	p.apart.Unlock()
	if e == nil { // let go meanwhile
		return nil, true, context.Canceled
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, one := range e.lines {
		if one.wrong || !onlyErrors {
			lines = append(lines, one.words)
		}
	}
	if len(lines) == 0 && e.deaf {
		return nil, true, drive.Sayf(noLog, p.name)
	}
	return lines[max(0, len(lines)-most):], true, nil
}

// crashed is the last crash of app since then, nil when there is none or when the AI tool did not open it.
func (p *anIPhone) crashed(ctx context.Context, app string, since time.Time) []string {
	p.apart.Lock()
	o := p.opened[app]
	p.apart.Unlock()
	if o == nil {
		return nil
	}
	select {
	case <-o.looked:
	case <-ctx.Done():
		return nil
	}
	if o.unsure {
		return nil
	}
	pid := 0
	if err := p.asked(ctx, "app", func(ctx context.Context, run wda.Runner) (err error) {
		_, pid, err = p.where(ctx, run, app)
		return err
	}); err != nil || pid != 0 {
		return nil
	}
	for began := time.Now(); ; {
		names, err := p.reports(ctx, o.program)
		if err != nil {
			return nil
		}
		names = slices.DeleteFunc(names, func(name string) bool { return o.old[name] })
		slices.Reverse(names)
		for _, name := range names[:min(len(names), crashReads)] {
			if lines := p.crashIn(ctx, name, app, since); lines != nil {
				return lines
			}
		}
		if since.IsZero() || time.Since(began) >= crashWait {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(crashEvery):
		}
	}
}

func (p *anIPhone) crashIn(ctx context.Context, name, app string, since time.Time) []string {
	var report []byte
	if err := p.asked(ctx, "crash", func(ctx context.Context, run wda.Runner) (err error) {
		report, err = wda.Report(ctx, run, p.phone.UDID, name)
		return err
	}); err != nil {
		return nil
	}
	lines, at := crashOf(app, strings.NewReader(string(report)), func(string) bool { return true })
	if lines == nil || since.IsZero() {
		return lines
	}
	when, err := time.Parse("2006-01-02 15:04:05.00 -0700", at)
	if err != nil || when.Before(since.Add(-clocksApart)) {
		return nil
	}
	return lines
}

// clocksApart is how far a phone's clock may be behind this computer's.
const clocksApart = 5 * time.Second
