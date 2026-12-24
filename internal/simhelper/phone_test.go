package simhelper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// ── A STAND-IN IPHONE ────────────────────────────────────────────────────────────────────────────────────────────────
//
// It has apps and processes, and Apple's tools are Go code that reads and changes them. A process of the helper is a real one, as on the
// stand-in Mac: this test program, started again. The cable is a forward of 127.0.0.1 that can be pulled.

const (
	adasUDID   = "00008140-0000C0FFEE0000A1"
	othersUDID = "00008110-0000C0FFEE0000B2"
	someApp    = "com.example.shop"
)

var (
	adas    = Phone{UDID: adasUDID, Name: "Ada's iPhone", IOS: "27.2", Trusts: true, DeveloperMode: true}
	paid    = ios.Team{ID: "TEAM7QZ4X2", Name: "Ada Lovelace"}
	another = ios.Team{ID: "CERT8KD3M1", Name: "Ada Lovelace (Personal Team)", Free: true}
)

type standInPhone struct {
	t     *testing.T
	modes []string // each launch takes the next one; the last one stays
	today time.Time

	mu        sync.Mutex
	said      []string
	command   [][]string
	apps      map[string]string // bundle id → its folder on the phone
	running   map[int]*exec.Cmd
	folderOf  map[int]string
	ended     map[int]chan struct{}
	covers    []string // the iPhones a profile made now is for
	expires   time.Time
	profiles  map[string]ios.Profile // by the built app's folder
	locked    bool
	refuses   []int // codes of iOS's own that a launch is refused with
	buildSays string
	cableOut  bool
	installs  int
	made      int // profiles
	attached  []ios.Device
	listed    []map[string]any
	deaf      bool // devicectl does not answer
	modeOff   bool // Developer Mode, as the iPhone itself says it
	modeMute  bool // and it does not say
	modeAsked int
}

func phoneOn(t *testing.T, modes ...string) (*Helper, *standInPhone) {
	t.Helper()
	was := lookEvery
	lookEvery = 20 * time.Millisecond
	s := &standInPhone{t: t, modes: modes, today: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
		apps: map[string]string{someApp: "/private/var/containers/Bundle/Application/1/Shop.app"}, running: map[int]*exec.Cmd{}, folderOf: map[int]string{},
		ended: map[int]chan struct{}{}, covers: []string{adasUDID}, profiles: map[string]ios.Profile{}}
	s.expires = s.today.AddDate(0, 0, 7)
	h := New(t.TempDir(), "1.2.3")
	h.on = system{goos: "darwin", arch: "arm64", source: fstest.MapFS{"a.m": {Data: []byte("one")}}, patience: 20 * time.Second,
		xcode: func(context.Context) (xcode, error) {
			return xcode{developer: "/Xcode", build: "27B52", lowestIOS: "15.0"}, nil
		},
		iPhones: func(context.Context) []ios.Device { return s.attached },
		tool:    func([]string) wda.Runner { return s.tool },
		teams:   func(context.Context) ([]ios.Team, error) { return []ios.Team{paid}, nil },
		profile: func(_ context.Context, file string) (ios.Profile, error) {
			data, err := os.ReadFile(file)
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.profiles[string(data)], err
		},
		forward: s.forward, cabled: func(string) (bool, error) { s.mu.Lock(); defer s.mu.Unlock(); return !s.cableOut, nil }, now: func() time.Time { return s.today },
		developerMode: func(_ context.Context, udid string) (bool, error) {
			if s.modeAsked++; udid != adasUDID {
				t.Errorf("another iPhone was asked: %s", udid)
			}
			if s.modeMute {
				return false, errors.New("no answer")
			}
			return !s.modeOff, nil
		}}
	t.Cleanup(func() {
		s.mu.Lock()
		for _, cmd := range s.running {
			_ = cmd.Process.Kill()
		}
		ended := slices.Collect(maps.Values(s.ended))
		s.mu.Unlock()
		for _, one := range ended {
			<-one
		}
		lookEvery = was
	})
	return h, s
}

func (s *standInPhone) forward(udid string, port uint16) (string, func(), error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			out := s.cableOut
			s.mu.Unlock()
			there, err := net.Dial("tcp4", "127.0.0.1:"+strconv.Itoa(int(port)))
			if out || err != nil {
				_ = c.Close()
				if err == nil {
					_ = there.Close()
				}
				continue
			}
			go func() { _, _ = io.Copy(there, c); _ = there.Close() }()
			go func() { _, _ = io.Copy(c, there); _ = c.Close() }()
		}
	}()
	return "http://" + l.Addr().String(), func() { _ = l.Close() }, nil
}

// tool is xcodebuild and devicectl.
func (s *standInPhone) tool(ctx context.Context, name string, args ...string) (string, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.command = append(s.command, append([]string{name}, args...))
	if strings.HasSuffix(name, "xcodebuild") {
		return s.build(args)
	}
	if name != "xcrun" || args[0] != "devicectl" {
		s.t.Errorf("%s %q was run", name, args)
		return "", 1, errors.New("no such tool")
	}
	if s.deaf {
		return "", 1, errors.New("no answer")
	}
	file := args[slices.Index(args, "--json-output")+1]
	answer := func(result any) (string, int, error) {
		data, _ := json.Marshal(map[string]any{"result": result})
		return "", 0, os.WriteFile(file, data, 0o600)
	}
	if args[1] == "list" {
		return answer(map[string]any{"devices": s.listed})
	}
	if args[4] != "--device" || args[5] != adasUDID && args[5] != othersUDID {
		s.t.Errorf("devicectl was not told which iPhone first: %q", args)
	}
	last := args[len(args)-1]
	switch what := args[2] + " " + args[3]; what {
	case "info lockState":
		return answer(map[string]any{"passcodeRequired": s.locked})
	case "info apps":
		var apps []map[string]string
		for id, folder := range s.apps {
			apps = append(apps, map[string]string{"bundleIdentifier": id, "url": "file://" + folder + "/"})
		}
		return answer(map[string]any{"apps": apps})
	case "info processes":
		processes := []map[string]any{{"processIdentifier": 1, "executable": "file:///sbin/launchd"}}
		for pid, folder := range s.folderOf {
			processes = append(processes, map[string]any{"processIdentifier": pid, "executable": "file://" + folder + "/WebDriverAgentRunner-Runner"})
		}
		return answer(map[string]any{"runningProcesses": processes})
	case "install app":
		s.said, s.installs = append(s.said, "install"), s.installs+1
		s.apps[bundleIDOf(last)] = fmt.Sprintf("/private/var/containers/Bundle/Application/%d/WebDriverAgentRunner-Runner.app", 100+s.installs)
		return answer(nil)
	case "uninstall app":
		s.said = append(s.said, "uninstall")
		delete(s.apps, last)
		return answer(nil)
	case "process terminate":
		s.said = append(s.said, "end")
		pid, _ := strconv.Atoi(last)
		if cmd := s.running[pid]; cmd != nil {
			_ = cmd.Process.Kill()
			ended := s.ended[pid]
			s.mu.Unlock()
			<-ended
			s.mu.Lock()
		}
		return "", 0, nil
	case "process launch":
		return s.launch(args, last, answer)
	default:
		s.t.Errorf("devicectl %s was run", what)
		return "", 1, errors.New("no such command")
	}
}

func (s *standInPhone) launch(args []string, id string, answer func(any) (string, int, error)) (string, int, error) {
	s.said = append(s.said, "launch")
	file := args[slices.Index(args, "--json-output")+1]
	if len(s.refuses) > 0 {
		code := s.refuses[0]
		data := fmt.Appendf(nil, `{"error":{"domain":"com.apple.dt.CoreDeviceError","code":10002,"userInfo":{"NSUnderlyingError":{"error":
			{"domain":"FBSOpenApplicationServiceErrorDomain","code":1,"userInfo":{"NSUnderlyingError":{"error":{"domain":"FBSOpenApplicationErrorDomain","code":%d}}}}}}}}`, code)
		_ = os.WriteFile(file, data, 0o600)
		return "", 1, errors.New("exit status 1")
	}
	folder, there := s.apps[id]
	if !there {
		return "", 1, errors.New("no such app")
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(args[slices.Index(args, "--environment-variables")+1]), &env); err != nil {
		return "", 1, err
	}
	launched := 0
	for _, one := range s.said {
		if one == "launch" {
			launched++
		}
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), standInMode+"="+s.modes[min(launched, len(s.modes))-1])
	for name, value := range env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	if err := cmd.Start(); err != nil {
		return "", 1, err
	}
	pid, ended := cmd.Process.Pid, make(chan struct{})
	s.running[pid], s.folderOf[pid], s.ended[pid] = cmd, folder, ended
	go func() {
		_ = cmd.Wait()
		s.mu.Lock()
		delete(s.folderOf, pid)
		delete(s.running, pid)
		s.mu.Unlock()
		close(ended)
	}()
	return answer(map[string]any{"process": map[string]any{"processIdentifier": pid}})
}

func (s *standInPhone) build(args []string) (string, int, error) {
	s.said = append(s.said, "build")
	if s.buildSays != "" {
		return s.buildSays, 65, errors.New("exit status 65")
	}
	setting := func(name string) string {
		for _, one := range args {
			if value, ok := strings.CutPrefix(one, name+"="); ok {
				return value
			}
		}
		return ""
	}
	app := filepath.Join(args[slices.Index(args, "-derivedDataPath")+1], "Build", "Products", "Debug-iphoneos", appName)
	if err := os.MkdirAll(app, 0o700); err != nil {
		return "", 1, err
	}
	id := setting("PRODUCT_BUNDLE_IDENTIFIER") + ".xctrunner"
	s.made++
	name := strconv.Itoa(s.made)
	s.profiles[name] = ios.Profile{AppID: setting("DEVELOPMENT_TEAM") + ".*", TeamID: setting("DEVELOPMENT_TEAM"), Expires: s.expires.Format(time.RFC3339), ProvisionedDevices: slices.Clone(s.covers)}
	return "", 0, errors.Join(
		os.WriteFile(filepath.Join(app, "Info.plist"), []byte(`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>`+id+`</string></dict></plist>`), 0o600),
		os.WriteFile(filepath.Join(app, "embedded.mobileprovision"), []byte(name), 0o600))
}

func (s *standInPhone) did(want ...string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.said, want) {
		s.t.Errorf("it was told\n  %v, want\n  %v", s.said, want)
	}
	s.said = nil
}

// change changes the stand-in while a helper may be running on it.
func (s *standInPhone) change(how func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	how()
}

// setUp is an iPhone after `setup-ios`: built, installed, and nothing running.
func setUp(t *testing.T, h *Helper, s *standInPhone) {
	t.Helper()
	modes := s.modes
	s.modes = []string{"answers"}
	if err := errors.Join(h.BuildForPhone(t.Context(), adas, paid), h.TryOnPhone(t.Context(), adas)); err != nil {
		t.Fatal(err)
	}
	s.did("build", "install", "launch", "end")
	s.modes = modes
}

// ── ITS NAME ─────────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheHelpersIdOnAnIPhoneIsMadeFromTheTeamAlone(t *testing.T) {
	// The first ten of `printf TEAM7QZ4X2 | shasum -a 256`.
	if id := PhoneID(paid.ID); id != "com.nthcase.agent.helper.40267cc27c" || !phoneIDShape.MatchString(id) {
		t.Errorf("the id is %s", id)
	}
	if PhoneID(paid.ID) == PhoneID(another.ID) {
		t.Error("two teams have one id")
	}
	if strings.HasPrefix(BundleID, PhoneID(paid.ID)) {
		t.Error("the simulators' helper has a team's id")
	}
}

// ── WHAT STANDS IN THE WAY ───────────────────────────────────────────────────────────────────────────────────────────

func listed(udid, name, version, pairing, developerMode string) map[string]any {
	return map[string]any{"hardwareProperties": map[string]any{"udid": udid, "platform": "iOS", "reality": "physical"},
		"connectionProperties": map[string]any{"pairingState": pairing},
		"deviceProperties":     map[string]any{"name": name, "osVersionNumber": version, "developerModeStatus": developerMode}}
}

func TestOneStepAtATimeInTheOrderTheyCanBeDone(t *testing.T) {
	on := []ios.Device{{UDID: adasUDID, Model: "Ada's iPhone", OsVersion: "27.2"}}
	silent := []ios.Device{{UDID: adasUDID}} // a phone that trusts nobody tells usbmuxd nothing
	for _, c := range []struct {
		name string
		with func(*Helper, *standInPhone)
		says string
	}{
		{"no Mac", func(h *Helper, _ *standInPhone) { h.on.goos = "linux" }, "Only a Mac can set up an iPhone. Do this on a Mac."},
		{"no Xcode", func(h *Helper, _ *standInPhone) {
			h.on.xcode = func(context.Context) (xcode, error) { return xcode{}, ErrNoXcode }
		}, "This Mac needs Xcode, Apple's free program for making apps. Install it from the App Store and open it once."},
		{"no iPhone", func(_ *Helper, s *standInPhone) {
			s.listed = []map[string]any{listed(adasUDID, "Ada's iPhone", "27.2", "paired", "enabled")}
		},
			"No iPhone is connected to this Mac. Connect yours with its cable and unlock it."},
		{"Xcode does not answer", func(_ *Helper, s *standInPhone) { s.attached, s.deaf = on, true }, "Xcode did not answer. Open it once and accept anything it asks."},
		{"too old", func(_ *Helper, s *standInPhone) {
			s.attached = []ios.Device{{UDID: adasUDID, Model: "Ada's iPhone", OsVersion: "16.7.2"}} // which devicectl does not know at all
		}, "Ada's iPhone has iOS 16.7.2, and this needs iOS 17 or later. Update it in Settings > General > Software Update, or use another iPhone."},
		{"not trusted", func(_ *Helper, s *standInPhone) {
			s.attached, s.listed = silent, []map[string]any{listed(adasUDID, "", "", "unpaired", "")}
		}, "This iPhone does not trust this Mac yet. Unlock it, tap Trust and enter its code. If it does not ask, pull the cable out and connect it again."},
		{"not trusted, and devicectl has not seen it", func(_ *Helper, s *standInPhone) { s.attached = silent },
			"This iPhone does not trust this Mac yet. Unlock it, tap Trust and enter its code. If it does not ask, pull the cable out and connect it again."},
		{"Developer Mode off", func(_ *Helper, s *standInPhone) {
			s.attached, s.listed = on, []map[string]any{listed(adasUDID, "Ada's iPhone", "27.2", "paired", "disabled")}
		}, "Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts. After that, unlock it and confirm."},
		{"Developer Mode off, which the iPhone says while devicectl does not", func(_ *Helper, s *standInPhone) {
			s.attached, s.modeOff, s.listed = on, true, []map[string]any{listed(adasUDID, "Ada's iPhone", "27.2", "paired", "")}
		}, "Developer Mode is off on this iPhone. On it, open Settings > Privacy & Security > Developer Mode and turn it on. It restarts. After that, unlock it and confirm."},
		{"nothing, though nobody says whether Developer Mode is on", func(_ *Helper, s *standInPhone) {
			s.attached, s.modeMute, s.listed = on, true, []map[string]any{listed(adasUDID, "Ada's iPhone", "27.2", "paired", "")}
		}, ""},
		{"trusted, and devicectl has not noticed", func(_ *Helper, s *standInPhone) {
			s.attached, s.listed = on, []map[string]any{listed(adasUDID, "Ada's iPhone", "27.2", "unpaired", "")}
		}, "This iPhone trusts this Mac, but Xcode has not noticed it yet. Keep the iPhone unlocked, pull the cable out and connect it again."},
		{"nothing", func(_ *Helper, s *standInPhone) {
			s.attached, s.listed = on, []map[string]any{listed(othersUDID, "Another", "16.0", "unpaired", "disabled"), listed(strings.ToLower(adasUDID), "Ada's iPhone", "27.2", "paired", "enabled")}
		}, ""},
		{"nothing, though devicectl does not say", func(_ *Helper, s *standInPhone) { s.attached = on }, ""},
	} {
		h, s := phoneOn(t)
		c.with(h, s)
		phones, err := h.Phones(t.Context())
		if err == nil {
			err = phones[0].Usable()
		}
		says := ""
		var step *Step
		if errors.As(err, &step) {
			says = step.Says
		} else if err != nil {
			t.Errorf("%s: %v is no step", c.name, err)
		}
		if says != c.says {
			t.Errorf("%s: it says\n  %s\nwant\n  %s", c.name, says, c.says)
		}
	}
}

// THE IPHONE IS ASKED OF DEVELOPER MODE ONLY WHERE DEVICECTL IS SILENT, and only one that would answer.
func TestTheIPhoneIsAskedOfDeveloperModeOnlyWhenNobodyElseSays(t *testing.T) {
	for name, c := range map[string]struct {
		version, pairing, mode string
		model                  string
		asked                  int
	}{
		"devicectl is silent":                {"27.2", "paired", "", "Ada's iPhone", 1},
		"devicectl says on":                  {"27.2", "paired", "enabled", "Ada's iPhone", 0},
		"devicectl says off":                 {"27.2", "paired", "disabled", "Ada's iPhone", 0},
		"it trusts nobody":                   {"", "unpaired", "", "", 0},
		"it is trusted and not noticed":      {"27.2", "unpaired", "", "Ada's iPhone", 0},
		"too old for the helper in any case": {"16.7", "paired", "", "Ada's iPhone", 0},
	} {
		h, s := phoneOn(t)
		s.attached = []ios.Device{{UDID: adasUDID, Model: c.model, OsVersion: c.version}}
		s.listed = []map[string]any{listed(adasUDID, c.model, c.version, c.pairing, c.mode)}
		if _, err := h.Phones(t.Context()); err != nil || s.modeAsked != c.asked {
			t.Errorf("%s: asked %d times, want %d (%v)", name, s.modeAsked, c.asked, err)
		}
	}
}

// ── AN XCODE OLDER THAN THE IPHONE ───────────────────────────────────────────────────────────────────────────────────

func TestWhichXcodeIsOlder(t *testing.T) {
	for _, c := range []struct {
		xcode, phone string
		older, byFar bool
	}{
		{"26.1", "27.2.5", true, true},
		{"27.0", "27.2", true, false},
		{"27", "27.1", true, false},
		{"27.2", "27.2.5", false, false}, // the third number is no matter of Xcode's
		{"27.3", "27.2.5", false, false},
		{"27.10", "27.9", false, false}, // numbers, and not letters
		{"27", "27.0", false, false},
		{"", "27.2", false, false},
		{"26.1", "", false, false},
		{"26.x", "27.2", false, false},
	} {
		if older, byFar := olderThan(c.xcode, c.phone); older != c.older || byFar != c.byFar {
			t.Errorf("%q beside %q: %v %v", c.xcode, c.phone, older, byFar)
		}
	}
}

// anXcodeFor is an Xcode on the disk that came with this iOS version, as far as the agent reads one.
func anXcodeFor(t *testing.T, version string) xcode {
	t.Helper()
	x := xcode{developer: t.TempDir(), build: "27B52", lowestIOS: "15.0"}
	if err := os.MkdirAll(x.sdkForPhones(), 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `<plist version="1.0"><dict><key>Version</key><string>` + version + `</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(x.sdkForPhones(), "SDKSettings.plist"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	return x
}

func TestAHelperThatStopsBesideAnOlderXcodeAsksForANewerOne(t *testing.T) {
	const stopped = "The helper app stopped twice as it was starting on Ada's iPhone. "
	for version, c := range map[string]struct{ says, older string }{
		"26.1": {stopped + "This Mac's Xcode is made for iOS 26.1, and the iPhone has iOS 27.2. Update Xcode in the App Store and open it once.", "26.1"},
		"27.1": {stopped + "Restart the iPhone. If you did that already, update Xcode in the App Store and open it once.", ""},
		"27.2": {stopped + "Restart the iPhone.", ""},
		"":     {stopped + "Restart the iPhone.", ""},
	} {
		h, s := phoneOn(t, "answers")
		x := anXcodeFor(t, version)
		h.on.xcode = func(context.Context) (xcode, error) { return x, nil }
		setUp(t, h, s)
		if older := h.OlderXcode(t.Context(), adas); older != c.older {
			t.Errorf("Xcode for %q: before the question it says %q, want %q", version, older, c.older)
		}
		s.modes = []string{"dies"}
		_, err := h.StartOnPhone(t.Context(), adas)
		var step *Step
		if !errors.As(err, &step) || step.Says != c.says || step.Reason == "" {
			t.Errorf("Xcode for %q: it says %v", version, err)
		}
	}
}

func TestTheTeamsAreNamedAndNoneIsSaid(t *testing.T) {
	h, _ := phoneOn(t)
	h.on.teams = func(context.Context) ([]ios.Team, error) {
		return []ios.Team{{ID: "TEAM7QZ4X2", Name: "Ada\x1b[31m\nLovelace"}, {ID: "CERT8KD3M1"}}, nil
	}
	teams, err := h.Teams(t.Context())
	if err != nil || teams[0].Name != "Ada [31m Lovelace" || teams[1].Name != "an Apple team without a name" {
		t.Errorf("%+v %v", teams, err)
	}
	for _, none := range []error{nil, errors.New("no")} {
		h.on.teams = func(context.Context) ([]ios.Team, error) { return nil, none }
		if _, err := h.Teams(t.Context()); !errors.Is(err, NoAccount()) {
			t.Errorf("no team: %v", err)
		}
	}
}

// ── BUILT ONCE, AND AGAIN WHEN IT HAS TO BE ──────────────────────────────────────────────────────────────────────────

func TestTheHelperForAnIPhoneIsBuiltAgainOnlyForAReason(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*Helper, *standInPhone)
		team   ios.Team
		again  bool
	}{
		{"nothing changed", func(*Helper, *standInPhone) {}, paid, false},
		{"the last minute of its profile", func(_ *Helper, s *standInPhone) { s.today = s.expires.Add(-time.Minute) }, paid, false},
		{"another agent folder's leftovers", func(h *Helper, _ *standInPhone) { _ = os.Mkdir(filepath.Join(h.folder, "phone-old"), 0o700) }, paid, false},
		{"another Xcode", func(h *Helper, _ *standInPhone) {
			h.on.xcode = func(context.Context) (xcode, error) {
				return xcode{developer: "/Xcode", build: "28A1", lowestIOS: "15.0"}, nil
			}
		}, paid, true},
		{"another agent", func(h *Helper, _ *standInPhone) { h.version = "1.2.4" }, paid, true},
		{"another source", func(h *Helper, _ *standInPhone) { h.on.source = fstest.MapFS{"a.m": {Data: []byte("two")}} }, paid, true},
		{"another team", func(*Helper, *standInPhone) {}, another, true},
		{"its profile has run out", func(_ *Helper, s *standInPhone) { s.today, s.expires = s.expires, s.expires.AddDate(0, 0, 7) }, paid, true},
		{"its profile is not for this iPhone", func(_ *Helper, s *standInPhone) {
			for name, p := range s.profiles {
				p.ProvisionedDevices = []string{othersUDID}
				s.profiles[name] = p
			}
		}, paid, true},
		{"its profile is gone", func(_ *Helper, s *standInPhone) { clear(s.profiles) }, paid, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, s := phoneOn(t, "answers")
			setUp(t, h, s)
			if err := h.PhoneReady(t.Context(), adas); err != nil {
				t.Fatalf("right after it was set up: %v", err)
			}
			c.change(h, s)
			if built := h.BuiltForPhone(t.Context(), adas, c.team); built == c.again {
				t.Errorf("it says built: %v", built)
			}
			if c.again && c.team == paid && h.PhoneReady(t.Context(), adas) == nil {
				t.Error("it says ready")
			}
			if c.again && c.team == paid { // a start never builds
				if _, err := h.StartOnPhone(t.Context(), adas); err == nil {
					t.Error("it started")
				}
				s.did()
			}
			if err := h.BuildForPhone(t.Context(), adas, c.team); err != nil {
				t.Fatal(err)
			}
			switch {
			case !c.again:
				s.did()
			case c.team == paid:
				s.did("build")
			default: // and the helper of the team before goes
				s.did("build", "uninstall")
			}
			if err := h.TryOnPhone(t.Context(), adas); err != nil {
				t.Fatal(err)
			}
			if c.again {
				s.did("install", "launch", "end")
			} else {
				s.did("launch", "end")
			}
			if err := h.PhoneReady(t.Context(), adas); err != nil {
				t.Errorf("afterwards: %v", err)
			}
		})
	}
}

func TestAProfileThatRanOutIsSaid(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	s.today = s.expires
	err := h.PhoneReady(t.Context(), adas)
	var not *NotSetUp
	if !errors.As(err, &not) || not.Says != "The helper app on Ada's iPhone has expired. With a free Apple account that happens after 7 days." {
		t.Errorf("it says %v", err)
	}
	h, _ = phoneOn(t)
	if err := h.PhoneReady(t.Context(), adas); !errors.As(err, &not) || not.Says != "Ada's iPhone needs a small helper app first." {
		t.Errorf("an iPhone nobody set up: %v", err)
	}
}

// The team and the iPhone are told to Xcode and kept nowhere: not in a name, not in a file of the agent's.
func TestWhatIsKeptOfAnIPhoneNamesNoTeamAndNoIPhone(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	var built []string
	for _, one := range s.command {
		if strings.HasSuffix(one[0], "xcodebuild") {
			built = one[5:] // behind the project and where to build
		}
	}
	want := signedRecipe(xcode{developer: "/Xcode"}, adas, paid.ID, PhoneID(paid.ID))
	if !slices.Equal(built, want) || !slices.Contains(built, "id="+adasUDID) || !slices.Contains(built, "DEVELOPMENT_TEAM="+paid.ID) ||
		!slices.Contains(built, "PRODUCT_BUNDLE_IDENTIFIER="+PhoneID(paid.ID)) || !slices.Contains(built, "-allowProvisioningDeviceRegistration") {
		t.Errorf("Xcode was told\n  %q", built)
	}
	if err := filepath.WalkDir(h.folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		said := path
		if !entry.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			said += string(data)
		}
		for _, secret := range []string{paid.ID, adasUDID, strings.ToLower(adasUDID), "Ada"} {
			if strings.Contains(said, secret) {
				t.Errorf("%s holds %s", path, secret)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// noDestination is what xcodebuild prints when it cannot build for the device it was given. The shape is Xcode's; names and ids are invented.
func noDestination(lines ...string) string {
	return "xcodebuild: error: Unable to find a destination matching the provided destination specifier:\n\t\t{ id:" + adasUDID + " }\n\n" +
		"\tAvailable destinations for the \"WebDriverAgentRunner\" scheme:\n\t\t{ platform:macOS, arch:arm64, id:0000, name:My Mac }\n\n" +
		"\tIneligible destinations for the \"WebDriverAgentRunner\" scheme:\n\t\t" + strings.Join(lines, "\n\t\t") + "\n"
}

const isMissing = "iOS 26.1 is not installed. Please download and install the platform from Xcode > Settings > Components."

// "UNABLE TO FIND A DESTINATION" IS A HEADING. What a person can do something about stands below it, beside their iPhone.
func TestABuildWithoutADestinationSaysWhy(t *testing.T) {
	line := func(udid, name, why string) string {
		return "{ platform:iOS, arch:arm64, id:" + udid + ", name:" + name + ", error:" + why + " }"
	}
	h, s := phoneOn(t)
	s.buildSays = noDestination(line(othersUDID, "Another", "Another is busy"), line(adasUDID, "Ada's {old} iPhone", isMissing))
	err := h.BuildForPhone(t.Context(), adas, paid)
	var step *Step
	if want := "Your Xcode needs iOS 26.1 to build for an iPhone, and it is not downloaded yet. In Xcode, open Settings > Components and download iOS 26.1. It is several GB."; !errors.As(err, &step) || step.Says != want {
		t.Errorf("it says %v", err)
	}

	for _, c := range []struct{ name, said, udid, want string }{
		{"this iPhone's own reason", noDestination(line(othersUDID, "Another", isMissing), line(adasUDID, "Ada's iPhone", "Ada's iPhone is busy")), adasUDID, "Ada's iPhone is busy"},
		{"another's says nothing of this one", noDestination(line(othersUDID, "Another", "Another is busy")), adasUDID, "Unable to find a destination matching the provided destination specifier:"},
		{"a missing iOS is the same for all", noDestination(line("placeholder", "Any iOS Device", isMissing)), adasUDID, isMissing},
		{"and for a simulator", noDestination(line("placeholder", "Any iOS Device", isMissing)), "", isMissing},
		{"no list at all", "xcodebuild: error: Unable to find a destination matching the provided destination specifier:\n", adasUDID, "Unable to find a destination matching the provided destination specifier:"},
		{"another complaint", "a.m:1:1: error: no such module\n" + line(adasUDID, "Ada's iPhone", isMissing), adasUDID, "no such module"},
		{"none", "words", adasUDID, "it ended"},
	} {
		if got := complaint([]byte(c.said), c.udid, errors.New("it ended")); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAFailedBuildIsToldWithoutIDsAndAddresses(t *testing.T) {
	h, s := phoneOn(t)
	s.buildSays = `project: error: No profiles for '` + PhoneID(paid.ID) + `.xctrunner' were found: ada@example.com, team TEAM7QZ4X2, has not registered ` + adasUDID + ` or ` + othersUDID
	err := h.BuildForPhone(t.Context(), adas, paid)
	var failed *BuildFailed
	if !errors.As(err, &failed) || failed.Reason != "No profiles for 'the helper app.xctrunner' were found: your Apple account team Ada Lovelace, has not registered Ada's iPhone or an iPhone" {
		t.Errorf("it says %+v", failed)
	}
	if h.LastFailure() != "" {
		t.Error("doctor would tell it as the simulators' failure")
	}
}

// ── STARTING, WATCHING, STOPPING ─────────────────────────────────────────────────────────────────────────────────────

func TestAHelperOnAnIPhoneStartsAnswersAndStays(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	s.command = nil
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := running.Ask(t.Context(), http.MethodGet, "/status", nil)
	if err != nil || answer.StatusCode != http.StatusOK {
		t.Fatalf("the helper did not answer: %v %v", answer, err)
	}
	answer.Body.Close()
	bare, err := http.Get(running.base + "/status")
	if err != nil || bare.StatusCode != http.StatusNotFound {
		t.Fatalf("a request without the key: %v %v", bare, err)
	}
	bare.Body.Close()
	if err := running.LetGo(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-running.Died():
	case <-time.After(10 * time.Second):
		t.Fatal("the helper was stopped, and its watch did not say so")
	}
	s.did("launch", "end") // it was there already, and it stays
	if _, there := s.apps[onAPhone(PhoneID(paid.ID))]; !there {
		t.Error("it was taken off")
	}
	if _, err := http.Get(running.base + "/status"); err == nil {
		t.Error("the forward was left open")
	}
}

// What it is started with is a port and the key's sum, each start's own, and that is all. iOS writes it to the phone's log.
func TestAStartOnAnIPhoneGivesAPortAndASumAndNoKey(t *testing.T) {
	h, s := phoneOn(t, "dies", "answers")
	setUp(t, h, s)
	s.command, s.modes = nil, []string{"dies", "answers"}
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, running.base, nil)
	running.admit(request)
	key := request.Header.Get(keyHeader)
	if err := running.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.did("launch", "launch", "end")
	var given []map[string]string
	for _, one := range s.command {
		if strings.Contains(strings.Join(one, " "), key) || key == "" {
			t.Error("the key is on a command line")
		}
		if at := slices.Index(one, "--environment-variables"); at >= 0 {
			var env map[string]string
			if err := json.Unmarshal([]byte(one[at+1]), &env); err != nil {
				t.Fatal(err)
			}
			given = append(given, env)
		}
	}
	if len(given) != 2 {
		t.Fatalf("%d starts", len(given))
	}
	for _, env := range given {
		port, err := strconv.Atoi(env["USE_PORT"])
		if err != nil || port <= 1024 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(env["NTH_AGENT_KEY_SHA256"]) || len(env) != 2 {
			t.Errorf("a start was given %v", env)
		}
	}
	if given[0]["USE_PORT"] == given[1]["USE_PORT"] || given[0]["NTH_AGENT_KEY_SHA256"] == given[1]["NTH_AGENT_KEY_SHA256"] {
		t.Error("two starts share a port or a key")
	}
}

func TestAHelperThatDoesNotStartOnAnIPhoneIsSaid(t *testing.T) {
	const twice = "The helper app stopped twice as it was starting on Ada's iPhone. Restart the iPhone."
	for _, c := range []struct {
		name string
		with func(*Helper, *standInPhone)
		says string
		did  []string
	}{
		{"it dies", func(_ *Helper, s *standInPhone) { s.modes = []string{"dies"} }, twice, []string{"launch", "launch"}},
		{"it never answers", func(h *Helper, s *standInPhone) { s.modes, h.on.patience = []string{"silent"}, 700*time.Millisecond }, twice,
			[]string{"launch", "end", "launch", "end"}},
		{"locked, and nothing that runs is ended", func(_ *Helper, s *standInPhone) { s.locked = true }, "Ada's iPhone is locked. Unlock it.", nil},
		{"locked as it was starting", func(_ *Helper, s *standInPhone) { s.refuses = []int{7} }, "Ada's iPhone is locked. Unlock it.", []string{"launch"}},
		{"the developer is not trusted", func(_ *Helper, s *standInPhone) { s.refuses = []int{3} },
			"Your iPhone wants to know that you trust yourself. On it, open Settings > General > VPN & Device Management, tap your Apple account and tap Trust.", []string{"launch"}},
		{"refused for another reason", func(_ *Helper, s *standInPhone) { s.refuses = []int{4} }, twice, []string{"launch", "launch"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, s := phoneOn(t, "answers")
			setUp(t, h, s)
			c.with(h, s)
			_, err := h.StartOnPhone(t.Context(), adas)
			var step *Step
			if !errors.As(err, &step) || step.Says != c.says || (c.says == twice) != (step.Reason != "") {
				t.Errorf("it says %+v (%v)", step, err)
			}
			s.did(c.did...)
			if len(s.folderOf) != 0 {
				t.Error("one was left running")
			}
		})
	}
}

// An agent that was killed left its helper running, with a key nobody has any more.
func TestALeftoverOnAnIPhoneIsEndedFirst(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	left, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	s.did("launch", "end", "launch")
	select {
	case <-left.Died():
	case <-time.After(10 * time.Second):
		t.Error("the first one is not known to be gone")
	}
	if err := running.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestACableThatIsPulledIsNotTheHelpersEnd(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	running.client.CloseIdleConnections()
	for _, deaf := range []bool{false, true} { // devicectl may reach the iPhone without its cable, or not
		s.change(func() { s.cableOut, s.deaf = true, deaf })
		select {
		case <-running.Died():
			t.Fatalf("the cable is out, and it is taken for dead (devicectl silent: %v)", deaf)
		case <-time.After(300 * time.Millisecond):
		}
	}
	s.change(func() { s.cableOut, s.deaf = false, false })
	if !running.answers(t.Context()) {
		t.Error("the cable is in again, and it does not answer")
	}
	// And one that really ends is noticed.
	s.change(func() { _ = s.running[running.pid].Process.Kill() })
	select {
	case <-running.Died():
	case <-time.After(10 * time.Second):
		t.Fatal("its process ended and nobody noticed")
	}
}

func TestAHelperThatSomebodyReplacedIsPutThereAgain(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	s.apps[onAPhone(PhoneID(paid.ID))] = "/private/var/containers/Bundle/Application/7/WebDriverAgentRunner-Runner.app" // iOS gives each install a folder
	if h.PhoneReady(t.Context(), adas) == nil {
		t.Error("it says ready")
	}
	if err := h.TryOnPhone(t.Context(), adas); err != nil {
		t.Fatal(err)
	}
	s.did("install", "launch", "end")
}

// ── TAKING IT OFF ────────────────────────────────────────────────────────────────────────────────────────────────────

func TestTheHelperIsTakenOffAnIPhoneAndNothingElseIs(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	near := PhoneID(paid.ID) // ids that only look like ours: a part of it, and one with more behind it
	s.change(func() { s.apps[near], s.apps[onAPhone(near)+"2"] = "/private/var/a/A.app", "/private/var/b/B.app" })
	found, err := h.TakeOffPhone(t.Context(), adas)
	if err != nil || !found {
		t.Fatalf("%v %v", found, err)
	}
	<-running.Died()
	s.did("launch", "end", "uninstall")
	if got := slices.Sorted(maps.Keys(s.apps)); !slices.Equal(got, slices.Sorted(slices.Values([]string{someApp, near, onAPhone(near) + "2"}))) {
		t.Errorf("the iPhone has %q", got)
	}
	left, _ := os.ReadDir(h.folder)
	for _, one := range left {
		if one.Name() != "lock" {
			t.Errorf("%s was left in the agent's folder", one.Name())
		}
	}
	if found, err := h.TakeOffPhone(t.Context(), adas); found || err != nil {
		t.Errorf("a second time: %v %v", found, err)
	}
	s.did()
}

func TestAnotherIPhoneKeepsItsHelper(t *testing.T) {
	h, s := phoneOn(t, "answers")
	s.covers = []string{adasUDID, othersUDID}
	setUp(t, h, s)
	other := Phone{UDID: othersUDID, Name: "Another", IOS: "27.2", Trusts: true, DeveloperMode: true}
	if err := h.BuildForPhone(t.Context(), other, paid); err != nil {
		t.Fatal(err)
	}
	s.did() // one build is for both
	if _, err := h.TakeOffPhone(t.Context(), adas); err != nil {
		t.Fatal(err)
	}
	if !h.BuiltForPhone(t.Context(), other, paid) {
		t.Error("the other iPhone's helper is gone")
	}
}

func TestAnIPhoneTooOldForItHasNone(t *testing.T) {
	h, s := phoneOn(t)
	old := adas
	old.IOS = "16.7.2"
	if found, err := h.TakeOffPhone(t.Context(), old); found || err != nil || len(s.command) != 0 {
		t.Errorf("%v %v after %q", found, err, s.command)
	}
}

func TestOnlyAnIPhonesIdIsUsed(t *testing.T) {
	h, s := phoneOn(t)
	for _, udid := range []string{"", "Ada's iPhone", adasUDID + " --all", "booted"} {
		p := adas
		p.UDID = udid
		_, started := h.StartOnPhone(t.Context(), p)
		_, off := h.TakeOffPhone(t.Context(), p)
		if h.BuildForPhone(t.Context(), p, paid) == nil || started == nil || off == nil || len(s.command) != 0 {
			t.Errorf("%q was used: %q", udid, s.command)
		}
	}
	h.on.goos = "windows"
	if _, err := h.StartOnPhone(t.Context(), adas); !errors.Is(err, NeedsAMac()) {
		t.Errorf("on Windows: %v", err)
	}
}

func TestTheRememberedTeamIsTheChosenOne(t *testing.T) {
	h, s := phoneOn(t, "answers")
	if _, chosen := h.Chosen(adas, []ios.Team{paid}); chosen {
		t.Error("nobody chose yet")
	}
	setUp(t, h, s)
	if team, chosen := h.Chosen(adas, []ios.Team{another, paid}); !chosen || team != paid {
		t.Errorf("%+v %v", team, chosen)
	}
	if _, chosen := h.Chosen(adas, []ios.Team{another}); chosen {
		t.Error("the team is gone from Xcode, and is chosen all the same")
	}
}

// ONLY THE CABLE IS USED. devicectl finds an iPhone over Wi-Fi too, so while the cable is out nothing is started, ended or asked there. What was
// left running is ended by the next start.
func TestWithoutTheCableNothingIsAskedOfTheIPhone(t *testing.T) {
	h, s := phoneOn(t, "answers")
	setUp(t, h, s)
	running, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	s.change(func() { s.cableOut = true })
	time.Sleep(50 * time.Millisecond) // a question that was under way ends
	s.mu.Lock()
	before := len(s.command)
	s.mu.Unlock()
	if err := running.Stop(t.Context()); !errors.Is(err, ios.ErrNoCable) {
		t.Errorf("stopped without the cable: %v", err)
	}
	if _, err := h.StartOnPhone(t.Context(), adas); !errors.Is(err, ios.ErrNoCable) {
		t.Errorf("started without the cable: %v", err)
	}
	s.mu.Lock()
	asked := s.command[before:]
	s.mu.Unlock()
	if len(asked) != 0 {
		t.Errorf("without the cable it was asked %q", asked)
	}
	s.change(func() { s.cableOut = false; s.command = nil })
	again, err := h.StartOnPhone(t.Context(), adas)
	if err != nil {
		t.Fatal(err)
	}
	s.did("launch", "end", "launch")
	if err := again.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestWhichAppIsTheAgentsOwn(t *testing.T) {
	for app, own := range map[string]bool{BundleID: true, onAPhone(PhoneID(paid.ID)): true, PhoneID(paid.ID): false, "com.example.WebDriverAgentRunner.xctrunner": false,
		"com.nthcase.agent.helper.0123456789a.xctrunner": false, "com.nthcase.agent.helper.shop": false, "": false} {
		if IsHelper(app) != own {
			t.Errorf("%q: %v", app, !own)
		}
	}
}
