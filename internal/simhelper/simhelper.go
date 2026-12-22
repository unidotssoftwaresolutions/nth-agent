// Package simhelper is the small helper app an AI tool drives an iOS simulator or a real iPhone through: WebDriverAgent, which
// reads the screen and touches it. Apple's own tools do neither. It began with simulators, which its name still says; what is
// different on a real iPhone is in the files that begin with phone.
//
// THE SOURCE IS CARRIED, NEVER THE APP. The helper holds Apple's test runner, which is not ours to give away, and it has to
// match the Xcode it runs beside. So the agent carries WebDriverAgent's source (WebDriverAgent/, clean, at the version and
// with the changes its CHANGES.md names) and builds it here, once, with the person's own Xcode (build.go).
//
// WHAT IT PROMISES:
//   - it answers on 127.0.0.1 alone, and only a request that carries the key made for that one start;
//   - a launch is never believed: it has started when it has answered, and its process is watched until then and after;
//   - a start that dies, or answers nothing in 90 seconds, is ended and tried once more, and then it says so (StoppedTwice);
//   - it is stopped from outside, by simctl or devicectl, never through its own stop address;
//   - it is taken off a simulator when the agent lets the simulator go (LetGo). On a real iPhone it stays, stopped.
//
// ONLY ON A MAC. Elsewhere every call answers ErrNeedsAMac, and the source is not in the program (source_other.go).
package simhelper

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// BundleID is the helper's name on a simulator: the project's own id, and the ending Xcode gives a test runner.
const BundleID = "com.nthcase.agent.helper.xctrunner"

// IconName is what the helper's icon is called on the Home Screen: the name Xcode gives a test runner's app. iOS shows the icon of every
// app a person can open, and has no way left to hide one, so it is the agent that leaves it out of what it tells.
const IconName = "WebDriverAgentRunner-Runner"

// keyHeader carries a start's key (WebDriverAgent/WebDriverAgentLib/Routing/FBWebServer.m reads it).
const keyHeader = "X-Nth-Agent-Key"

const (
	// startPatience is how long one start has, from the launch to the first answer. MEASURED: 3 to 7 seconds on a simulator that
	// is at rest; 32 to 35 on one that is still opening, which keeps the whole Mac busy; 49 to 54 on a new one that opens for the
	// first time. WAS: 20 seconds. Waiting costs nothing: a helper that dies is noticed at once, and only one that hangs is waited
	// for to the end.
	startPatience = 90 * time.Second
	// tidyPatience is how long ending or removing the helper may take, also when the caller has given up.
	tidyPatience = 15 * time.Second
	// watchEvery is how often a running helper's process is looked at.
	watchEvery = 500 * time.Millisecond
)

var (
	// ErrNeedsAMac is every call on a computer that is not a Mac.
	ErrNeedsAMac = errors.New("iOS simulators need a Mac")
	// ErrNoXcode is a Mac without Xcode, or with Apple's command line tools alone. Who asked about a real iPhone reads it too.
	ErrNoXcode = errors.New("This Mac needs Xcode, Apple's free program for making apps. An iPhone and an iOS simulator both need it. Install it from the App Store, open it once, then ask again.")
)

// IOSToo is what doctor and `mcp setup` say after "AI tool", on a Mac without Xcode that is not for Android phones alone. IT ASKS FOR XCODE FOR THOSE
// ONLY: it stands beside the steps for an Android phone, which needs none.
const IOSToo = "can use an iPhone or an iOS simulator too. For those, install Xcode from the App Store first and open it once."

// BuildFailed is an Xcode that could not build the helper. Reason is the first thing Xcode complained about, for doctor.
type BuildFailed struct{ Reason string }

func (e *BuildFailed) Error() string {
	return "Your Xcode could not build the helper app. Open Xcode once, accept anything it asks, then ask again."
}

// StoppedTwice is a helper that did not start on a simulator, twice. Reason is what was seen the second time.
type StoppedTwice struct{ Simulator, Reason string }

func (e *StoppedTwice) Error() string {
	return "The helper app stopped twice as it was starting on " + e.Simulator +
		". Restart the simulator (Device > Restart), then ask again."
}

// Simulator is one simulator of this Mac, already open.
type Simulator struct {
	UDID string
	Name string // as a person knows it: "iPhone 17"
	IOS  string // its version, "26.2"; "" when nobody asked
}

var udidShape = regexp.MustCompile(`^[0-9A-Fa-f]{8}(?:-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// Helper builds and starts the helper for this Mac's simulators.
type Helper struct {
	folder  string // where built helpers are kept
	version string // this agent's version
	on      system
	one     sync.Mutex // one build at a time in this process; a lock file keeps the others of this account out
}

// New is the helper of this agent's version, kept in this agent's own folder.
func New(configDir, version string) *Helper {
	return &Helper{folder: filepath.Join(state.Folder(configDir), "ios-helper"), version: version, on: thisComputer()}
}

// Start builds the helper if it has to, puts it on the simulator, starts it, and answers when it has answered.
func (h *Helper) Start(ctx context.Context, sim Simulator) (*Running, error) {
	if h.on.goos != "darwin" {
		return nil, ErrNeedsAMac
	}
	if !udidShape.MatchString(sim.UDID) {
		return nil, errors.New("not a simulator's id")
	}
	app, xcode, err := h.build(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.simctl(ctx, xcode, nil, "install", sim.UDID, app); err != nil {
		tidy, done := tidying(ctx) // it may be there all the same: the caller gave up as it was put there
		defer done()
		_ = h.remove(tidy, xcode, sim)
		return nil, fmt.Errorf("the helper app could not be put on %s: %w", sim.Name, err)
	}
	for range 2 {
		var running *Running
		if running, err = h.launch(ctx, xcode, sim); err == nil {
			return running, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	tidy, done := tidying(ctx)
	defer done()
	_ = h.remove(tidy, xcode, sim)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, &StoppedTwice{Simulator: sim.Name, Reason: err.Error()}
}

// launch is one start, with a port and a key of its own. One that fails is ended before it answers.
func (h *Helper) launch(ctx context.Context, xcode xcode, sim Simulator) (*Running, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	key := rand.Text()
	running := answering("http://127.0.0.1:"+strconv.Itoa(port), key)
	running.helper, running.xcode, running.sim, running.on = h, xcode, sim, onSimulator{h, xcode, sim}
	if err = running.begin(ctx, port, key); err != nil {
		tidy, done := tidying(ctx)
		defer done()
		_ = running.end(tidy)
		return nil, err
	}
	go running.watch()
	return running, nil
}

// answering is a helper that is to answer at base, to key alone.
func answering(base, key string) *Running {
	return &Running{
		died: make(chan struct{}), base: base,
		admit:  func(r *http.Request) { r.Header.Set(keyHeader, key) },
		client: &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (r *Running) begin(ctx context.Context, port int, key string) error {
	on := r.helper.on
	ctx, done := within(ctx, on.patience)
	defer done()
	// simctl gives the app what is named SIMCTL_CHILD_, and iOS writes all of it to the simulator's log. So the helper is
	// given the key's sum, which tells nobody a key of 130 random bits.
	sum := sha256.Sum256([]byte(key))
	libraries := filepath.Join(r.xcode.simulatorPlatform(), "Developer")
	said, err := r.helper.simctl(ctx, r.xcode, []string{
		"SIMCTL_CHILD_NTH_AGENT_KEY_SHA256=" + hex.EncodeToString(sum[:]),
		"SIMCTL_CHILD_USE_PORT=" + strconv.Itoa(port),
		"SIMCTL_CHILD_DYLD_FRAMEWORK_PATH=" + filepath.Join(libraries, "Library", "Frameworks") + ":" + filepath.Join(libraries, "Library", "PrivateFrameworks"),
		"SIMCTL_CHILD_DYLD_LIBRARY_PATH=" + filepath.Join(libraries, "usr", "lib"),
	}, "launch", "--terminate-running-process", r.sim.UDID, BundleID)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		return fmt.Errorf("it could not be launched: %w", err)
	}
	if r.pid, err = launchedAs(said); err != nil {
		return err
	}
	return r.settles(ctx)
}

// within is the time one start has, and what is said when it is over.
func within(ctx context.Context, patience time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, patience, errors.New("it answered nothing in "+patience.String()))
}

// settles waits until a helper that was launched has answered, with its process alive.
func (r *Running) settles(ctx context.Context) error {
	for {
		if !r.on.alive(ctx, r) {
			return errors.New("its process ended as it was starting")
		}
		if r.answers(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// answers: the helper says it is there. A connection refused is an answer not yet given, like any other failure.
func (r *Running) answers(ctx context.Context) bool {
	ctx, done := context.WithTimeout(ctx, 2*time.Second)
	defer done()
	answer, err := r.Ask(ctx, http.MethodGet, "/status", nil)
	if err != nil {
		return false
	}
	defer answer.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(answer.Body, 64<<10))
	return err == nil && answer.StatusCode == http.StatusOK
}

// launchedAs reads the process id simctl prints: "com.example.app: 4242".
func launchedAs(said []byte) (int, error) {
	for line := range strings.Lines(string(said)) {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), BundleID+": "); ok {
			if pid, err := strconv.Atoi(after); err == nil && pid > 1 {
				return pid, nil
			}
		}
	}
	return 0, errors.New("the launch named no process")
}

// freePort is a port of 127.0.0.1 nobody listens on. Somebody could take it before the helper does: then the helper's
// process ends, and the second start has another port and another key.
func freePort() (int, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Running is a helper that has answered. Its key is held in a function, so printing a Running never shows it.
type Running struct {
	helper *Helper
	xcode  xcode
	sim    Simulator
	base   string
	admit  func(*http.Request)
	client *http.Client
	pid    int
	died   chan struct{} // closed when the process is gone, however it went
	on     device
}

// device is what a helper runs on, asked and told from outside.
type device interface {
	alive(ctx context.Context, r *Running) bool // its process is there; also when that could not be asked
	watch(r *Running)                           // lasts as long as the process does
	end(ctx context.Context, r *Running) error  // ends the process, and waits until it is gone
	letGo(ctx context.Context) error            // takes the helper off, where it does not stay
}

// onSimulator is a simulator: its apps are processes of this Mac.
type onSimulator struct {
	helper *Helper
	xcode  xcode
	sim    Simulator
}

// Ask sends one request with this start's key. The helper's own stop address is refused: it is stopped with Stop.
func (r *Running) Ask(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	if !strings.HasPrefix(path, "/") || strings.Contains(strings.ToLower(path), "shutdown") {
		return nil, errors.New("the helper app is not asked for " + strconv.Quote(path))
	}
	request, err := http.NewRequestWithContext(ctx, method, r.base+path, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	r.admit(request)
	return r.client.Do(request)
}

// Died is closed when the helper's process is gone.
func (r *Running) Died() <-chan struct{} { return r.died }

func (r *Running) watch() {
	r.on.watch(r)
	close(r.died)
}

func (s onSimulator) alive(_ context.Context, r *Running) bool { return s.helper.on.alive(r.pid) }

func (s onSimulator) watch(r *Running) {
	for s.helper.on.alive(r.pid) {
		time.Sleep(watchEvery)
	}
}

// Stop ends the helper and leaves it where it is.
func (r *Running) Stop(ctx context.Context) error {
	select {
	case <-r.died: // it is gone already, and its process id may be somebody else's by now
		return nil
	default:
	}
	tidy, done := tidying(ctx)
	defer done()
	return r.end(tidy)
}

// LetGo ends the helper, and takes it off a simulator: what the agent does when it lets a device go.
func (r *Running) LetGo(ctx context.Context) error {
	stopped := r.Stop(ctx)
	tidy, done := tidying(ctx)
	defer done()
	return errors.Join(stopped, r.on.letGo(tidy))
}

func (r *Running) end(ctx context.Context) error {
	r.client.CloseIdleConnections()
	return r.on.end(ctx, r)
}

func (s onSimulator) letGo(ctx context.Context) error { return s.helper.remove(ctx, s.xcode, s.sim) }

// end terminates the helper from outside and waits until its process is gone. simctl refuses to terminate an app that is
// not running, so its refusal counts only while the process is there.
func (s onSimulator) end(ctx context.Context, r *Running) error {
	_, err := s.helper.simctl(ctx, s.xcode, nil, "terminate", s.sim.UDID, BundleID)
	for r.pid > 0 && s.helper.on.alive(r.pid) {
		select {
		case <-ctx.Done():
			return errors.Join(errors.New("the helper app is still running on "+s.sim.Name), err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

// remove takes the helper off a simulator, running or not.
func (h *Helper) remove(ctx context.Context, xcode xcode, sim Simulator) error {
	if _, err := h.simctl(ctx, xcode, nil, "uninstall", sim.UDID, BundleID); err != nil {
		return fmt.Errorf("the helper app could not be taken off %s: %w", sim.Name, err)
	}
	return nil
}

func (h *Helper) simctl(ctx context.Context, xcode xcode, also []string, args ...string) ([]byte, error) {
	return h.on.run(ctx, append(xcode.environment(), also...), "/usr/bin/xcrun", append([]string{"simctl"}, args...)...)
}

// tidying is a time of its own for ending and removing, so a caller that gave up still leaves nothing behind.
func tidying(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), tidyPatience)
}
