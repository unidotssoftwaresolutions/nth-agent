// Package simulator is the platform behind drive.Driver for the iOS simulators that are open on a Mac.
//
// TWO HANDS DO IT. Xcode's own simctl lists the simulators and their apps, reads a log (apps.go), and opens, stops, installs and removes an app
// (touch.go). It can neither read a screen nor touch one, so for those a small helper app is put on the simulator (internal/simhelper; its life is
// helper.go's, what it is asked look.go's, and how it touches touch.go's).
//
// EVERY PICTURE COMES FROM THE HELPER, the first one too. simctl takes one without it, and that one shows the last letter typed into a password
// field for two seconds, as the simulator's own screen does: 22 of 38 pictures taken as a password was typed had a letter of it. The helper's
// pictures are Apple's test runner's, in which iOS leaves out what a password field holds: 0 of 85.
package simulator

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// Mac is what the driver asks of the Mac. THE TEST SEAM: simhelper.Helper on a person's computer (Here), and a stand-in in a test.
type Mac interface {
	Open(ctx context.Context) ([]simhelper.Simulator, error)
	Simctl(ctx context.Context, args ...string) ([]byte, error)
	Built(ctx context.Context) (bool, error)
	Build(ctx context.Context) error
	Start(ctx context.Context, sim simhelper.Simulator) (Helper, error)
	Sweep(ctx context.Context, sim simhelper.Simulator) (found bool, err error)
}

// Helper is the helper app, started on one simulator.
type Helper interface {
	Ask(ctx context.Context, method, path string, body io.Reader) (*http.Response, error)
	Died() <-chan struct{}
	LetGo(ctx context.Context) error
}

// Here is this computer.
func Here(h *simhelper.Helper) Mac { return here{h} }

type here struct{ *simhelper.Helper }

func (h here) Start(ctx context.Context, sim simhelper.Simulator) (Helper, error) {
	running, err := h.Helper.Start(ctx, sim)
	if err != nil {
		return nil, err // and not a *Running that is nil
	}
	return running, nil
}

// Driver is the platform.
type Driver struct {
	Mac     Mac
	IPhones ios.Lister // the real iPhones that are attached, which get a line of their own; nil asks for none
	Crashes string     // the folder macOS keeps crash reports in

	mu       sync.Mutex
	building *job // the build under way, or the last one (helper.go)
	stop     context.CancelFunc
}

const (
	needsMac = "iPhones and iOS simulators need a Mac. To see the Android phones here, call devices without platform."
	restart  = "restart the simulator (Device > Restart)"
	// late and held are shorter than the sentences Android keeps word for word: one fact, and one step.
	late = "%s took too long to answer, and may have done what was asked. Call screen to see before doing it again."
	held = "%s is in use by %s or another AI tool. Use another simulator, or ask the person to close that one."
	// onlyHere is said once a test of an app on a simulator is saved: the moment the person can run it, and the first moment it matters.
	onlyHere = "The build on this simulator stays on this Mac, and NthCase runs the test with one of its own. " +
		"If the app in NthCase has none yet, upload the .app folder Xcode built, zipped, before you run it."
)

func (d *Driver) Platform() string { return "iOS" }

func (d *Driver) Words() drive.Words {
	return drive.Words{AppID: "bundle id", Program: "Xcode", NoDevice: simhelper.ErrNoneOpen.Error(),
		NotFound: "Ask the person to open it in Device Hub, or in the Simulator app on an older Xcode, then ask again.", Late: late, Held: held, Saved: onlyHere,
		Kind: drive.Kind{Noun: "simulator", Emulated: "simulator", Here: "open", List: "devices with platform ios",
			Unheard: "Ask the person to " + restart, Back: "open it again", Restart: restart}}
}

// Devices is the simulators that are open. A real iPhone that is attached is named as one that cannot be used.
func (d *Driver) Devices(ctx context.Context) (inventory.Outcome, error) {
	attached := make(chan []inventory.Unusable, 1)
	go func() { attached <- d.attached(ctx) }()
	open, err := d.Mac.Open(ctx)
	iphones := <-attached
	if err != nil && !errors.Is(err, simhelper.ErrNoneOpen) { // which is Words.NoDevice
		var lines []string
		for _, u := range iphones {
			lines = append(lines, u.Remedy)
		}
		return inventory.Outcome{}, drive.Sayf("%s", strings.Join(append(lines, inWords(err)), "\n"))
	}
	var sims []inventory.Offerable
	for _, s := range open {
		sims = append(sims, inventory.Offerable{ID: s.UDID, Model: s.Name, Manufacturer: "Apple", OsVersion: s.IOS, Emulator: true})
	}
	slices.SortFunc(sims, func(a, b inventory.Offerable) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.ID, b.ID))
	})
	return inventory.Answered(inventory.IOS, sims, iphones), nil
}

// iPhonesWithin bounds the question about real iPhones, which are not what was asked for.
const iPhonesWithin = 3 * time.Second

// attached is the real iPhones on this Mac's cable. They are listed, and nothing else is done to them.
func (d *Driver) attached(ctx context.Context) []inventory.Unusable {
	if d.IPhones == nil {
		return nil
	}
	ctx, done := context.WithTimeout(ctx, iPhonesWithin)
	defer done()
	var iphones []inventory.Unusable
	for _, p := range (ios.Probe{List: d.IPhones, Enabled: true}).Outcome(ctx).Offerable() {
		name := strings.Join(strings.Fields(p.Model), " ")
		if name == "" {
			name = "The attached iPhone" // one that does not trust this Mac keeps its name to itself
		}
		iphones = append(iphones, inventory.Unusable{ID: p.ID, State: "a real iPhone",
			Remedy: name + ": an AI tool cannot use a real iPhone yet. It can use the iOS Simulator on this Mac."})
	}
	return iphones
}

func (d *Driver) Unusable(u inventory.Unusable) (string, bool) { return u.Remedy, false }

func (d *Driver) StillHere(ctx context.Context, id string) (bool, error) {
	open, err := d.Mac.Open(ctx)
	if errors.Is(err, simhelper.ErrNoneOpen) {
		return false, nil
	}
	return slices.ContainsFunc(open, func(s simhelper.Simulator) bool { return s.UDID == id }), err
}

var udidShape = regexp.MustCompile(`^[0-9A-F]{8}(-[0-9A-F]{4}){3}-[0-9A-F]{12}$`)

func (d *Driver) Owns(id string) bool { return udidShape.MatchString(id) }

func (d *Driver) Logged(o inventory.Offerable) sessionlog.Device {
	return sessionlog.Device{ID: o.ID, Name: o.Name(), IOS: o.OsVersion, Emulator: o.Emulator}
}

func (d *Driver) Open(o inventory.Offerable) drive.Device {
	ctx, stop := context.WithCancel(context.Background())
	return &hand{on: d, sim: simhelper.Simulator{UDID: o.ID, Name: o.Name(), IOS: o.OsVersion}, life: ctx, end: stop}
}

// appShape is a bundle id's. Apple allows letters, digits, hyphens and dots; a simulator takes an underscore too.
var appShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)+$`)

func (d *Driver) IsApp(app string) bool { return len(app) <= 155 && appShape.MatchString(app) }

// Untypable: the helper types any letter of any language, as a keyboard of the simulator's would. A control character is no letter: a line
// break would press enter, and a delete would take away what the field held.
func (d *Driver) Untypable(text string) rune {
	for _, r := range text {
		if unicode.IsControl(r) {
			return r
		}
	}
	return 0
}

func (d *Driver) Explain(_ string, err error) error {
	if words := inWords(err); words != "" {
		return drive.Sayf("%s", words)
	}
	if errors.Is(err, drive.ErrGone) {
		return drive.ErrGone
	}
	return nil
}

// inWords is an error whose words are made for the AI tool, "" for any other.
func inWords(err error) string {
	var failed *simhelper.BuildFailed
	var twice *simhelper.StoppedTwice
	switch {
	case errors.Is(err, simhelper.ErrNeedsAMac):
		return needsMac
	case errors.Is(err, simhelper.ErrNoXcode), errors.Is(err, simhelper.ErrNoIOS), errors.Is(err, simhelper.ErrNoneOpen), errors.Is(err, simhelper.ErrXcodeWaits),
		errors.As(err, &failed), errors.As(err, &twice):
		return err.Error()
	}
	return ""
}

// Close ends a build that is under way. The server is ending.
func (d *Driver) Close() {
	d.mu.Lock()
	building, stop := d.building, d.stop
	d.mu.Unlock()
	if building != nil {
		stop()
		<-building.done
	}
}

// Instructions is what an AI tool is told once, in place of drive.Instructions, on a Mac with Xcode. Codex reads the first 512 characters.
const Instructions = "Drives the Android phones, and on a Mac the iOS simulators, on this computer. " +
	"If the person means an iPhone or simulator, call devices with platform ios first. Call elements to read the screen: it costs least. " +
	"Call screen to see it. Act by id from the latest elements; when an id is refused, call elements again. " +
	"x, y and boxes (left,top,right,bottom) are pixels of the screen picture. Set secret when you type a password. " +
	"It is the person's own phone: ask before you buy, send, post or delete."
