package simhelper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// ── A STAND-IN MAC ───────────────────────────────────────────────────────────────────────────────────────────────────
//
// Its Xcode and its simctl are Go code, and the helper it launches is a real process: this test program, started again with
// standInMode set. So the waiting, the watching and the ending below are done to a process that lives and dies.

const standInMode = "SIMHELPER_STAND_IN"

func TestMain(m *testing.M) {
	if mode := os.Getenv(standInMode); mode != "" {
		standIn(mode)
		return
	}
	os.Exit(m.Run())
}

// standIn is the helper's process: "answers", "silent" (it lives and never answers) or "dies" (it ends at once).
func standIn(mode string) {
	switch mode {
	case "dies":
		return
	case "answers":
		want := os.Getenv("NTH_AGENT_KEY_SHA256")
		go func() {
			_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("USE_PORT"), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if sum := sha256.Sum256([]byte(r.Header.Get(keyHeader))); hex.EncodeToString(sum[:]) != want {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write([]byte(`{"value":{"ready":true}}`))
			}))
		}()
	}
	time.Sleep(time.Minute) // never left behind for longer, whatever a test does
}

type standInMac struct {
	t        *testing.T
	modes    []string // each launch takes the next one; the last one stays
	refuses  string   // a simctl verb that fails
	buildErr string   // what Xcode says when it cannot build

	mu        sync.Mutex
	said      []string // each command, in order: "build", "install", "launch", "terminate", "uninstall"
	builds    [][]string
	launches  [][]string // each launch's environment
	arguments [][]string
	process   map[int]chan struct{} // closed when that process has ended
	last      *exec.Cmd
}

func (m *standInMac) alive(pid int) bool {
	m.mu.Lock()
	ended := m.process[pid]
	m.mu.Unlock()
	select {
	case <-ended:
		return false
	default:
		return ended != nil
	}
}

func (m *standInMac) run(ctx context.Context, env []string, program string, args ...string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.arguments = append(m.arguments, append([]string{program}, args...))
	if program == "/usr/bin/xcodebuild" {
		m.said = append(m.said, "build")
		m.builds = append(m.builds, args)
		if m.buildErr != "" {
			return []byte(m.buildErr), errors.New("exit status 65")
		}
		makeApp(m.t, filepath.Join(args[slices.Index(args, "-derivedDataPath")+1], "Build", "Products", "Debug-iphonesimulator", appName))
		return nil, nil
	}
	verb := args[1]
	m.said = append(m.said, verb)
	if verb == m.refuses {
		return nil, errors.New("simctl said no")
	}
	switch verb {
	case "launch":
		m.launches = append(m.launches, env)
		mode := m.modes[min(len(m.launches), len(m.modes))-1]
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), standInMode+"="+mode)
		for _, one := range env {
			if given, ok := strings.CutPrefix(one, "SIMCTL_CHILD_"); ok {
				cmd.Env = append(cmd.Env, given)
			}
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		ended := make(chan struct{})
		go func() { _ = cmd.Wait(); close(ended) }()
		m.process[cmd.Process.Pid], m.last = ended, cmd
		return fmt.Appendf(nil, "%s: %d\n", BundleID, cmd.Process.Pid), nil
	case "terminate":
		if m.last == nil || m.last.Process.Kill() != nil {
			return nil, errors.New("found nothing to terminate") // as simctl says of an app that is not running
		}
	}
	return nil, nil
}

func makeApp(t *testing.T, app string) {
	t.Helper()
	if err := os.MkdirAll(app, 0o700); err != nil {
		t.Fatal(err)
	}
	info := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + BundleID + `</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(app, "Info.plist"), []byte(info), 0o600); err != nil {
		t.Fatal(err)
	}
}

var aSimulator = Simulator{UDID: "11111111-2222-3333-4444-555555555555", Name: "iPhone 17"}

func helperOn(t *testing.T, modes ...string) (*Helper, *standInMac) {
	t.Helper()
	mac := &standInMac{t: t, modes: modes, process: map[int]chan struct{}{}}
	h := New(t.TempDir(), "1.2.3")
	h.on = system{goos: "darwin", arch: "arm64", source: fstest.MapFS{"a.m": {Data: []byte("one")}},
		patience: 20 * time.Second, run: mac.run, alive: mac.alive,
		xcode: func(context.Context) (xcode, error) {
			return xcode{developer: "/Xcode", build: "27B52", lowestIOS: "15.0"}, nil
		}}
	t.Cleanup(func() {
		mac.mu.Lock()
		defer mac.mu.Unlock()
		if mac.last != nil {
			_ = mac.last.Process.Kill()
		}
		for _, ended := range mac.process {
			<-ended
		}
	})
	return h, mac
}

func (m *standInMac) did(want ...string) {
	m.t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Equal(m.said, want) {
		m.t.Errorf("the Mac was told\n  %v, want\n  %v", m.said, want)
	}
}

func environmentOf(env []string, name string) string {
	for _, one := range env {
		if value, ok := strings.CutPrefix(one, name+"="); ok {
			return value
		}
	}
	return ""
}

// ── STARTING, WATCHING, STOPPING ─────────────────────────────────────────────────────────────────────────────────────

func TestAHelperStartsAnswersAndIsTakenAway(t *testing.T) {
	h, mac := helperOn(t, "answers")
	running, err := h.Start(t.Context(), aSimulator)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := running.Ask(t.Context(), http.MethodGet, "/status", nil)
	if err != nil || answer.StatusCode != http.StatusOK {
		t.Fatalf("the helper did not answer: %v %v", answer, err)
	}
	answer.Body.Close()
	// Without the key it refuses, so what passed above is the key and nothing else.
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
	mac.did("build", "install", "launch", "terminate", "uninstall")
	if err := running.Stop(t.Context()); err != nil {
		t.Fatalf("stopping what is gone: %v", err)
	}
	mac.did("build", "install", "launch", "terminate", "uninstall")
}

// A death on start is noticed by its process, long before the 20 seconds, and tried once more.
func TestADeathOnStartIsTriedOnceMore(t *testing.T) {
	h, mac := helperOn(t, "dies", "answers")
	began := time.Now()
	running, err := h.Start(t.Context(), aSimulator)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("the death was noticed after %s: the process is not watched", took)
	}
	if err := running.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	mac.did("build", "install", "launch", "terminate", "launch", "terminate")
	// The second start has a key and a port of its own.
	for _, name := range []string{"SIMCTL_CHILD_NTH_AGENT_KEY_SHA256", "SIMCTL_CHILD_USE_PORT"} {
		first, second := environmentOf(mac.launches[0], name), environmentOf(mac.launches[1], name)
		if first == "" || second == "" || first == second {
			t.Errorf("%s is missing, or is the same on both starts", name)
		}
	}
}

func TestTwoDeathsStopAndSaySo(t *testing.T) {
	h, mac := helperOn(t, "dies")
	_, err := h.Start(t.Context(), aSimulator)
	var twice *StoppedTwice
	if !errors.As(err, &twice) || !strings.Contains(twice.Reason, "process ended") {
		t.Fatalf("got %v", err)
	}
	const says = "The helper app stopped twice as it was starting on iPhone 17. Restart the simulator (Device > Restart), then ask again."
	if err.Error() != says {
		t.Errorf("it says\n  %s, want\n  %s", err, says)
	}
	mac.did("build", "install", "launch", "terminate", "launch", "terminate", "uninstall")
}

// The limit is 90 seconds, and it is held here with a shorter one: a helper that lives and never answers is ended, twice.
func TestAHelperThatNeverAnswersIsEndedAtTheLimit(t *testing.T) {
	if on := thisComputer(); on.patience != 90*time.Second {
		t.Fatalf("a start has %s, and must have 90 seconds", on.patience)
	}
	h, mac := helperOn(t, "silent")
	h.on.patience = 700 * time.Millisecond
	began := time.Now()
	_, err := h.Start(t.Context(), aSimulator)
	took := time.Since(began)
	var twice *StoppedTwice
	if !errors.As(err, &twice) || !strings.Contains(twice.Reason, "answered nothing in 700ms") {
		t.Fatalf("got %v (%+v)", err, twice)
	}
	if took < 2*h.on.patience {
		t.Errorf("two starts of %s each were given up after %s", h.on.patience, took)
	}
	mac.did("build", "install", "launch", "terminate", "launch", "terminate", "uninstall")
	for pid := range mac.process {
		if mac.alive(pid) {
			t.Error("a helper that never answered was left running")
		}
	}
}

// The launch command's own word is not believed, and its failure is one start like any other.
func TestALaunchThatFailsIsAStart(t *testing.T) {
	h, mac := helperOn(t, "answers")
	mac.refuses = "launch"
	_, err := h.Start(t.Context(), aSimulator)
	var twice *StoppedTwice
	if !errors.As(err, &twice) || !strings.Contains(twice.Reason, "simctl said no") {
		t.Fatalf("got %v", err)
	}
	mac.did("build", "install", "launch", "terminate", "launch", "terminate", "uninstall")
}

func TestACallerWhoGivesUpLeavesNothingBehind(t *testing.T) {
	h, mac := helperOn(t, "silent")
	ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer stop()
	if _, err := h.Start(ctx, aSimulator); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	mac.did("build", "install", "launch", "terminate", "uninstall")
}

func TestAHelperThatDiesLaterIsNoticed(t *testing.T) {
	h, mac := helperOn(t, "answers")
	running, err := h.Start(t.Context(), aSimulator)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-running.Died():
		t.Fatal("it runs, and its watch says it is gone")
	default:
	}
	_ = mac.last.Process.Kill()
	select {
	case <-running.Died():
	case <-time.After(10 * time.Second):
		t.Fatal("its process ended and nobody noticed")
	}
}

// The helper is stopped from outside. Its own stop address is never asked, and the key is on no command line and in no text
// a Running is printed as.
func TestTheStopAddressIsRefusedAndTheKeyIsNotShown(t *testing.T) {
	h, mac := helperOn(t, "answers")
	running, err := h.Start(t.Context(), aSimulator)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/wda/shutdown", "/WDA/Shutdown?x=1", "status", "@example.com/"} {
		if _, err := running.Ask(t.Context(), http.MethodGet, path, nil); err == nil {
			t.Errorf("%s was asked", path)
		}
	}
	request, _ := http.NewRequest(http.MethodGet, running.base, nil)
	running.admit(request)
	key := request.Header.Get(keyHeader)
	if len(key) < 26 {
		t.Fatalf("a key of %d characters", len(key))
	}
	if strings.Contains(fmt.Sprintf("%v %+v %#v", running, *running, *running), key) {
		t.Error("printing a Running shows its key")
	}
	if strings.Contains(fmt.Sprint(mac.arguments), key) || strings.Contains(fmt.Sprint(mac.launches), key) {
		t.Error("the key is on a command line, which every account of the Mac can read, or in the environment, which iOS logs")
	}
	if err := running.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAMacAndOnlyASimulatorsId(t *testing.T) {
	h, mac := helperOn(t, "answers")
	for _, id := range []string{"", "booted", "all", "--help", "00008030-001A2B3C4D5E6F70"} {
		if _, err := h.Start(t.Context(), Simulator{UDID: id}); err == nil {
			t.Errorf("%q was taken for a simulator", id)
		}
	}
	h.on.goos = "linux"
	_, started := h.Start(t.Context(), aSimulator)
	_, asked := h.Built(t.Context())
	for _, err := range []error{started, asked, h.Build(t.Context())} {
		if !errors.Is(err, ErrNeedsAMac) {
			t.Errorf("not on a Mac: %v", err)
		}
	}
	mac.did()
}

// ── BUILDING AND KEEPING ─────────────────────────────────────────────────────────────────────────────────────────────

func TestAHelperIsBuiltOnceForEachXcodeAgentAndSource(t *testing.T) {
	h, mac := helperOn(t)
	built := func(want int, after string) {
		t.Helper()
		if ready, err := h.Built(t.Context()); err != nil || ready != (len(mac.builds) == want) {
			t.Errorf("after %s: Built says %v %v, with %d builds so far", after, ready, err, len(mac.builds))
		}
		for range 2 {
			if err := h.Build(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if len(mac.builds) != want {
			t.Errorf("after %s: %d builds, want %d", after, len(mac.builds), want)
		}
	}
	built(1, "nothing")
	of := func(build, lowest string) {
		h.on.xcode = func(context.Context) (xcode, error) {
			return xcode{developer: "/Xcode", build: build, lowestIOS: lowest}, nil
		}
	}
	of("27C10", "15.0")
	built(2, "another Xcode")
	h.version = "1.2.4"
	built(3, "another agent")
	h.on.source = fstest.MapFS{"a.m": {Data: []byte("two")}}
	built(4, "another source")
	of("27C10", "16.0")
	built(5, "another lowest iOS")
	of("27B52", "15.0")
	h.version, h.on.source = "1.2.3", fstest.MapFS{"a.m": {Data: []byte("one")}}
	built(5, "going back to the first")

	// Each is built for a simulator, for the lowest iOS the Xcode has, with nothing signed and nothing asked of Apple.
	for _, args := range mac.builds {
		line := strings.Join(args, " ")
		for _, must := range []string{"build-for-testing", "generic/platform=iOS Simulator", "CODE_SIGNING_ALLOWED=NO", "ARCHS=arm64"} {
			if !strings.Contains(line, must) {
				t.Errorf("a build without %s: %s", must, line)
			}
		}
		if regexp.MustCompile(`(?i)allowProvisioning|TEAM|PROFILE|authenticationKey|IDENTITY`).MatchString(line) {
			t.Errorf("a build that could sign or talk to Apple: %s", line)
		}
	}
	if !slices.Contains(mac.builds[0], "IPHONEOS_DEPLOYMENT_TARGET=15.0") || !slices.Contains(mac.builds[4], "IPHONEOS_DEPLOYMENT_TARGET=16.0") {
		t.Error("a build is not for the lowest iOS its Xcode has")
	}
}

func TestABuildThatFailsLeavesNothingAndIsTriedAgain(t *testing.T) {
	h, mac := helperOn(t)
	mac.buildErr = "note: hello\n/x/y.m:3:1: error: no such thing\n/x/z.m:1:1: error: another\n"
	err := h.Build(t.Context())
	var failed *BuildFailed
	if !errors.As(err, &failed) || failed.Reason != "no such thing" {
		t.Fatalf("got %v (%+v)", err, failed)
	}
	if err.Error() != "Your Xcode could not build the helper app. Open Xcode once, accept anything it asks, then ask again." {
		t.Errorf("it says %q", err)
	}
	if entries, _ := os.ReadDir(h.folder); len(entries) != 2 || entries[0].Name() != "lock" || entries[1].Name() != failure {
		t.Errorf("a failed build left %v", entries)
	}
	mac.buildErr = ""
	if err := h.Build(t.Context()); err != nil || len(mac.builds) != 2 {
		t.Errorf("the next build: %v, %d builds", err, len(mac.builds))
	}
}

func TestTwoAtOnceBuildOnce(t *testing.T) {
	h, mac := helperOn(t)
	other := &Helper{folder: h.folder, version: h.version, on: h.on} // as another agent of this account: no shared memory
	var both sync.WaitGroup
	for _, one := range []*Helper{h, other, h, other} {
		both.Go(func() {
			if err := one.Build(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	if len(mac.builds) != 1 {
		t.Errorf("%d builds", len(mac.builds))
	}
}

func TestHalfABuildAndAnOldHelperAreCleared(t *testing.T) {
	h, _ := helperOn(t)
	for name, age := range map[string]time.Duration{underWay + "123": 0, "26A1-0.9.0-aaa": 31 * 24 * time.Hour, "27A1-1.0.0-bbb": 5 * 24 * time.Hour} {
		makeApp(t, filepath.Join(h.folder, name, appName))
		when := time.Now().Add(-age)
		if err := os.Chtimes(filepath.Join(h.folder, name), when, when); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Build(t.Context()); err != nil {
		t.Fatal(err)
	}
	var left []string
	entries, _ := os.ReadDir(h.folder)
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	if len(left) != 3 || !slices.Contains(left, "27A1-1.0.0-bbb") || !slices.Contains(left, "lock") {
		t.Errorf("left: %v; want the lock, the new helper and the one used five days ago", left)
	}
}

// The selected Xcode, or the one in Applications when only Apple's command line tools are selected, or ErrNoXcode.
func TestFindingXcode(t *testing.T) {
	mac := t.TempDir()
	install := func(name, build string) string {
		developer := filepath.Join(mac, name, "Contents", "Developer")
		sdk := filepath.Join(developer, "Platforms", "iPhoneSimulator.platform", "Developer", "SDKs", "iPhoneSimulator.sdk")
		if err := os.MkdirAll(sdk, 0o700); err != nil {
			t.Fatal(err)
		}
		for path, text := range map[string]string{
			filepath.Join(developer, "..", "version.plist"): `<key>ProductBuildVersion</key><string>` + build + `</string>`,
			filepath.Join(sdk, "SDKSettings.plist"): `<key>SupportedTargets</key><dict><key>iphonesimulator</key><dict>` +
				`<key>MinimumDeploymentTarget</key><string>15.0</string></dict></dict>`,
		} {
			if err := os.WriteFile(path, []byte(`<plist version="1.0"><dict>`+text+`</dict></plist>`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return developer
	}
	selected, other, tools := install("Xcode.app", "27B52"), install("Xcode-26.app", "26F1"), filepath.Join(mac, "CommandLineTools")
	for _, c := range []struct {
		selected  string
		installed []string
		want      string
	}{
		{selected, []string{other}, "27B52"}, {tools, []string{other}, "26F1"}, {"", []string{tools, selected}, "27B52"}, {tools, nil, ""},
	} {
		found, err := findXcode(c.selected, c.installed)
		if found.build != c.want || (c.want == "") != errors.Is(err, ErrNoXcode) || c.want != "" && found.lowestIOS != "15.0" {
			t.Errorf("selected %q, installed %v: %+v %v", c.selected, c.installed, found, err)
		}
	}
}

// Nothing of the person's own environment reaches Xcode or the helper but who they are.
func TestThePersonsOwnVariablesStayOut(t *testing.T) {
	t.Setenv("XCODE_XCCONFIG_FILE", "/a/file")
	t.Setenv("SIMCTL_CHILD_USE_IP", "0.0.0.0")
	for _, one := range (xcode{developer: "/Xcode"}).environment() {
		if name, _, _ := strings.Cut(one, "="); !slices.Contains([]string{"DEVELOPER_DIR", "PATH", "LANG", "HOME", "USER", "LOGNAME", "TMPDIR"}, name) {
			t.Errorf("%s is passed on", name)
		}
	}
}
