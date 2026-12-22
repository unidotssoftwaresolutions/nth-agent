package simulator

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── A REAL IPHONE ────────────────────────────────────────────────────────────────────────────────────────────────────
//
// It is somebody's own phone, and that is most of what differs from a simulator:
//   - NOTHING IS BUILT OR SIGNED HERE. Only `setup-ios` does, once the person said yes. A start with nothing built says that command.
//   - IT MAY BE LOCKED. That is asked before a start, since iOS opens nothing on a locked phone, and before each look. It is never unlocked here,
//     and what a locked screen shows is not read.
//   - ITS CABLE MAY COME OUT, which is a pause and no end: the helper goes on, and so does the session when the cable is back. ONLY THE CABLE IS
//     USED. devicectl would reach the phone over Wi-Fi too, so the cable is looked at before it is asked anything.
//   - ITS LOG IS READ LIVE or not at all (phone_log.go), and its crash reports are the person's: only those of an app the AI tool opened are read.
//
// What stops, installs and removes an app on it is in touch.go, with the simulators'.

// IPhones is what the driver asks about the real iPhones on this Mac's cable. THE TEST SEAM: simhelper.Helper and the cable on a person's
// computer (Attached), and a stand-in in a test.
type IPhones interface {
	Phones(ctx context.Context) ([]simhelper.Phone, error)
	PhoneReady(ctx context.Context, p simhelper.Phone) error
	StartOnPhone(ctx context.Context, p simhelper.Phone) (Helper, error)
	// Devicectl is Apple's tool, which each command names one phone and one app to (internal/wda).
	Devicectl(ctx context.Context) (wda.Runner, error)
	OnTheCable(udid string) (bool, error)
	ListenTo(ctx context.Context, udid string, pid int, each func(ios.Line)) error
	Profile(ctx context.Context, file string) (ios.Profile, error)
}

// Attached is this computer's.
func Attached(h *simhelper.Helper) IPhones { return attached{h} }

type attached struct{ *simhelper.Helper }

func (a attached) StartOnPhone(ctx context.Context, p simhelper.Phone) (Helper, error) {
	running, err := a.Helper.StartOnPhone(ctx, p)
	if err != nil {
		return nil, err // and not a *Running that is nil
	}
	return running, nil
}

func (attached) OnTheCable(udid string) (bool, error) { return ios.OnTheCable(udid) }

func (attached) ListenTo(ctx context.Context, udid string, pid int, each func(ios.Line)) error {
	return ios.ListenTo(ctx, udid, pid, each)
}

func (attached) Profile(ctx context.Context, file string) (ios.Profile, error) {
	return ios.ReadProfile(ctx, file)
}

// ── WHAT IT IS CALLED ────────────────────────────────────────────────────────────────────────────────────────────────

const (
	onlyOnThePhone = "The app on this iPhone stays there, and NthCase runs the test with a build of its own. " +
		"If the app in NthCase has none yet, upload its .ipa file before you run it."
	away       = "%s is not on the cable any more. Ask the person to connect it again, then call elements and go on."
	quiet      = "No such line of %s was heard on %s yet: an iPhone's log is read only as it is written. Do the step again, then call logs."
	installing = "%s is still being put on %s. Ask again in half a minute."
	wakePhone  = "Only the person can wake %s. Ask them to unlock it, then try again."
	notDone    = "%s did not do it. Ask the person to unlock it and to connect its cable again, then ask again."
	unanswered = "The helper app on %s gave no answer. Call elements to see where the screen is, then go on."
	notHeard   = "On %s an app's log is read only from when you open it. Open %s with open_app, do the step again, then call logs."
	noLog      = "The log of %s could not be read. Ask the person to connect its cable again, do the step again, then call logs."
	notTaken   = "iOS did not accept %s on %s. Build it again in Xcode for this iPhone, then install it."
	notOpened  = "%s is not running on %s, and only a crash of an app you opened is read there. Open it with open_app first."
	untrusted  = "iOS does not trust who made %s yet. On the iPhone, open Settings > General > VPN & Device Management, tap the developer and tap Trust. Then ask again."
	unread     = "The iPhone on this Mac's cable could not be read. Unlock it and connect its cable again, then ask again."
)

var phoneWords = drive.Words{AppID: "bundle id", Program: "Xcode", NoDevice: noneHere,
	NotFound: "Ask the person to connect it with its cable and unlock it, then ask again.",
	Late:     late, Held: "%s is in use by %s or another AI tool. Ask the person to close that one, then ask again.",
	Away: away, Installing: installing, Quiet: quiet, Saved: onlyOnThePhone,
	Kind: drive.Kind{Noun: "iPhone", Real: "real iPhone", Here: "connected", List: list,
		Unheard: "Check its cable", Back: "connect it again", Restart: "restart the iPhone"}}

// aPhonesID is the shape of the id an AI tool is given for an iPhone. IT IS NOT THE IPHONE'S OWN (internal/drive/ids.go says why).
var aPhonesID = regexp.MustCompile(`^iphone-[0-9a-f]{8}$`)

var aPhonesOwnID = regexp.MustCompile(`^(?:[0-9A-Fa-f]{8}-[0-9A-Fa-f]{16}|[0-9a-f]{40})$`)

// IDOf is the id an AI tool is given for the iPhone whose own is udid; any other id is left as it is. A person sets an AI tool up for one iPhone
// by the id `nth-agent devices` shows.
func IDOf(udid string) string {
	if !aPhonesOwnID.MatchString(udid) {
		return udid
	}
	return drive.IDFor("iphone", strings.ToUpper(udid))
}

// IDOf and Hide are drive.Driver's.
func (d *Driver) IDOf(name string) string { return IDOf(name) }

func (d *Driver) Hide(text string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, phone := range d.known {
		text = drive.Hide(text, phone.UDID, id)
	}
	return text
}

// Hold is hold for the ids an AI tool is given: a phone is claimed on the whole Mac by its own, as connect and setup-ios do.
func (d *Driver) Hold(hold func(id string) (release func(), err error)) func(id string) (func(), error) {
	return func(id string) (func(), error) {
		if phone, ok := d.phone(id); ok {
			id = phone.UDID
		}
		return hold(id)
	}
}

// phone is the iPhone that was listed under id.
func (d *Driver) phone(id string) (simhelper.Phone, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	phone, ok := d.known[id]
	return phone, ok
}

func (d *Driver) setUp() string {
	return "Ask the person to run this in Terminal, then ask again: " + d.SetUp
}

// ── FINDING IT ───────────────────────────────────────────────────────────────────────────────────────────────────────

// iPhonesWithin bounds the questions about the iPhones, so that one that does not answer keeps nobody from a simulator.
const iPhonesWithin = 15 * time.Second

// iPhones is those on the cable: ready ones, those that wait for a step of the person's, and whether they could not be read.
type iPhones struct {
	ready   []inventory.Offerable
	waiting []inventory.Unusable
	unread  bool
}

func (d *Driver) iPhones(ctx context.Context) (all iPhones) {
	if d.IPhones == nil {
		return all
	}
	ctx, done := context.WithTimeout(ctx, iPhonesWithin)
	defer done()
	phones, err := d.IPhones.Phones(ctx)
	if err != nil {
		all.unread = !errors.Is(err, simhelper.ErrNoPhone)
		return all
	}
	why := make([]error, len(phones))
	var asked sync.WaitGroup
	for i, p := range phones {
		if why[i] = p.Usable(); why[i] == nil {
			asked.Go(func() { why[i] = d.IPhones.PhoneReady(ctx, p) })
		}
	}
	asked.Wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.known == nil {
		d.known = map[string]simhelper.Phone{}
	}
	for i, p := range phones {
		id := IDOf(p.UDID)
		d.known[id] = p
		if why[i] == nil {
			all.ready = append(all.ready, inventory.Offerable{ID: id, Model: calledFirst(p), Manufacturer: "Apple", OsVersion: p.IOS})
			continue
		}
		words := d.inWords("", why[i])
		if words == "" {
			words = "It could not be read. Ask the person to unlock it and to connect its cable again, then ask again."
		}
		all.waiting = append(all.waiting, inventory.Unusable{ID: id, State: "not ready", Remedy: lineOf(id, p, words)})
	}
	slices.SortFunc(all.ready, byName)
	return all
}

func calledFirst(p simhelper.Phone) string {
	if p.Name == "" {
		return "The iPhone"
	}
	return p.Name
}

// lineOf is the line of an iPhone that waits. Its name stands before words that do not say it.
func lineOf(id string, p simhelper.Phone, words string) string {
	if p.Name != "" && !strings.Contains(words, p.Name) {
		id += ", " + p.Name
	}
	return id + ": " + words
}

func (d *Driver) stillOnTheCable(p simhelper.Phone) (bool, error) {
	there, err := d.IPhones.OnTheCable(p.UDID)
	if err == nil && !there {
		return false, drive.ErrAway
	}
	return there, err
}

// ── USING IT ─────────────────────────────────────────────────────────────────────────────────────────────────────────

// anIPhone is a real one, on the cable.
type anIPhone struct {
	*hand
	phone simhelper.Phone

	apart  sync.Mutex
	opened map[string]*anOpened // the apps the AI tool opened (phone_log.go)
	ears   []*ear               // what listens to them
}

var (
	errNotDone    = errors.New("the iPhone did not do it")
	errUnanswered = errors.New("the helper app gave no answer")
)

// away is ErrAway while the cable is out.
func (p *anIPhone) away() error {
	if _, err := p.on.stillOnTheCable(p.phone); errors.Is(err, drive.ErrAway) {
		return err
	}
	return nil
}

// asked has devicectl do something, over the cable alone, within the time one answer has.
func (p *anIPhone) asked(ctx context.Context, what string, do func(ctx context.Context, run wda.Runner) error) error {
	_, err := drive.Timed(ctx, what, func() (string, error) {
		ctx, stop := context.WithTimeout(ctx, drive.AnswerWithin)
		defer stop()
		return "", p.told(ctx, do)
	})
	return err
}

// told is asked with a time that is the caller's. What devicectl says of a failure is Apple's and names itself, so it is not repeated: its codes
// say when the phone is locked, and the cable is looked at again.
func (p *anIPhone) told(ctx context.Context, do func(ctx context.Context, run wda.Runner) error) error {
	if err := p.away(); err != nil {
		return err
	}
	run, err := p.on.IPhones.Devicectl(ctx)
	if err == nil {
		err = do(ctx, run)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if away := p.away(); away != nil {
		return away
	}
	var refused *wda.Refused
	var step *simhelper.Step
	switch {
	case errors.As(err, &refused) && refused.ForLock():
		return drive.ErrLocked
	case errors.As(err, &step), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return errors.Join(errNotDone, err)
}

func (p *anIPhone) sweep(context.Context) {} // a start ends one that was left there

func (p *anIPhone) build(context.Context) (*job, bool, error) { return nil, false, nil } // which only setup-ios does

func (p *anIPhone) start(ctx context.Context) (Helper, error) {
	return p.on.IPhones.StartOnPhone(ctx, p.phone)
}

func (p *anIPhone) notStarted(ctx context.Context, err error) error {
	var step *simhelper.Step
	var not *simhelper.NotSetUp
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ios.ErrNoCable), p.away() != nil:
		return drive.ErrAway
	case errors.Is(err, simhelper.ErrLocked):
		return drive.ErrLocked
	case errors.As(err, &step), errors.As(err, &not):
		return err
	}
	return errors.Join(errNotDone, err)
}

// started is said for the first start of a session alone. The AI tool knows from then on what a start does.
func (p *anIPhone) started(context.Context) *drive.Notice {
	p.on.mu.Lock()
	defer p.on.mu.Unlock()
	if p.on.sentHome[p.phone.UDID] {
		return nil
	}
	if p.on.sentHome == nil {
		p.on.sentHome = map[string]bool{}
	}
	p.on.sentHome[p.phone.UDID] = true
	// No app is named with it: iOS keeps many of a person's in memory at once, and which ones is not asked.
	return &drive.Notice{What: "Starting the helper sent the iPhone to its Home Screen."}
}

func (p *anIPhone) unanswered(err error) error {
	switch away := p.away(); {
	case errors.Is(err, context.Canceled):
		return err
	case away != nil:
		return away
	case errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return errors.Join(errUnanswered, err) // whose own words name an address
}

// endsWithin: it is asked every two seconds, and devicectl after it when it does not answer.
func (p *anIPhone) endsWithin() time.Duration { return 6 * time.Second }

func (p *anIPhone) wake() string { return strings.Replace(wakePhone, "%s", p.name, 1) }

// measure asks the helper for the screen in points, and a picture of it for its pixels. No list of iPhones is needed, so one of next year is read
// as well.
func (p *anIPhone) measure(ctx context.Context, run Helper) (s size, last bool) {
	if run == nil {
		return s, false
	}
	said, err := p.hand.ask(ctx, run, "size", http.MethodGet, "/wda/screen", nil)
	var points struct {
		Screen struct{ Width, Height float64 } `json:"screenSize"`
	}
	if err != nil || json.Unmarshal([]byte(said), &points) != nil || points.Screen.Width < 1 || points.Screen.Height < 1 {
		return s, false
	}
	shot, err := p.photograph(ctx, run)
	if err != nil {
		return s, false
	}
	b := shot.image.Bounds()
	s.width, s.height = min(b.Dx(), b.Dy()), max(b.Dx(), b.Dy())
	s.scale = float64(s.height) / math.Max(points.Screen.Width, points.Screen.Height)
	return s, true
}

func (p *anIPhone) glimpse(ctx context.Context) (*drive.Look, error) {
	l := &drive.Look{At: time.Now()}
	err := p.asked(ctx, "locked", func(ctx context.Context, run wda.Runner) (err error) {
		l.Locked, err = wda.Locked(ctx, run, p.phone.UDID)
		return err
	})
	return l, err
}

func (p *anIPhone) apps(ctx context.Context) (apps []drive.App, err error) {
	err = p.asked(ctx, "apps", func(ctx context.Context, run wda.Runner) error {
		listed, err := wda.Apps(ctx, run, p.phone.UDID)
		for _, a := range listed {
			if !simhelper.IsHelper(a.ID) {
				apps = append(apps, drive.App{ID: a.ID, Name: a.Name, Icon: !a.Hidden, Installed: !a.Came})
			}
		}
		return err
	})
	slices.SortFunc(apps, func(a, b drive.App) int { return strings.Compare(a.ID, b.ID) })
	return apps, err
}

// where is the folder of the app of exactly this id, and its process, 0 when it does not run.
func (p *anIPhone) where(ctx context.Context, run wda.Runner, app string) (folder string, pid int, err error) {
	apps, err := wda.Apps(ctx, run, p.phone.UDID)
	if err != nil {
		return "", 0, err
	}
	for _, a := range apps {
		if a.ID == app && a.Folder != "" {
			pid, err = wda.ProcessIn(ctx, run, p.phone.UDID, a.Folder)
			return a.Folder, pid, err
		}
	}
	return "", 0, nil
}

func (p *anIPhone) open(ctx context.Context, app string) error {
	pid, program := 0, ""
	err := p.asked(ctx, "open", func(ctx context.Context, run wda.Runner) (err error) {
		pid, program, err = wda.Open(ctx, run, p.phone.UDID, app)
		var refused *wda.Refused
		if errors.As(err, &refused) && refused.ForTrust() {
			return drive.Sayf(untrusted, app)
		}
		return err
	})
	if err != nil {
		return err
	}
	p.remember(app, program)
	p.listen(app, pid)
	return nil
}

func (p *anIPhone) close() {
	p.apart.Lock()
	defer p.apart.Unlock()
	for _, e := range p.ears {
		e.stop()
	}
	p.ears = nil
}
