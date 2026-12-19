package doctor

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// ── AN_AGENT_ANYONE_CAN_SET_UP: the screen a new customer reads, on whole made-up computers ─────────────────────────

// computer is one made-up computer: its system, what is on its PATH, and what its owner said.
type computer struct {
	system string
	has    string // programs on PATH, by name
	files  []string
	vars   map[string]string
	set    platforms.Decision
	appium error // what asking for Appium's status answers
	phones []inventory.Offerable
	apples []inventory.Offerable
	heard  platforms.Heard // what the farm said this workspace tests
	adbUID int             // the other account that runs adb's server, 0 for none
}

var refused = errors.New("dial tcp 127.0.0.1:4723: connect: connection refused")

func (m computer) look(name string) (string, error) {
	for _, each := range strings.Fields(m.has) {
		if each == name {
			return "/usr/bin/" + name, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func (m computer) outcomes() []inventory.Outcome {
	droid := inventory.NotAsked(inventory.Android)
	if !m.set.Skips()[inventory.Android] {
		droid = inventory.CouldNotAsk(inventory.Android, "adb was not found", "see doctor")
		if _, err := m.look("adb"); err == nil {
			droid = inventory.Answered(inventory.Android, m.phones, nil)
		}
		if m.adbUID != 0 {
			droid = inventory.CouldNotAsk(inventory.Android, "another account has them", "see whose")
		}
	}
	apple := inventory.NotAsked(inventory.IOS)
	if m.system != "darwin" {
		apple = inventory.NotHere(inventory.IOS, ios.NeedsAMac)
	} else if !m.set.Skips()[inventory.IOS] {
		apple = inventory.Answered(inventory.IOS, m.apples, nil)
	}
	return []inventory.Outcome{droid, apple}
}

func (m computer) env() Env {
	sdk := android.Where{System: m.system, Home: "/home/ada", LookPath: m.look,
		Getenv: func(name string) string { return m.vars[name] },
		IsFile: func(path string) bool {
			for _, f := range m.files {
				if f == path {
					return true
				}
			}
			return false
		}}
	return Env{System: m.system, Platforms: m.set, Workspace: m.heard, LookPath: m.look, SDK: &sdk,
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			switch {
			case name == "appium" && len(args) > 0 && args[0] == "driver":
				return "- uiautomator2@7.5.2 [installed (npm)]\n- xcuitest@9.1.0 [installed (npm)]", nil
			case name == "xcodebuild" && !strings.Contains(m.has, "Xcode"):
				return "", errors.New("xcode-select: error: tool 'xcodebuild' requires Xcode")
			}
			return "", nil
		},
		DialTimeout: func(_, _ string, _ time.Duration) (net.Conn, error) {
			if m.adbUID != 0 {
				here, _ := net.Pipe()
				return here, nil
			}
			return nil, refused
		},
		AdbServerOwner:   func(net.Conn) (int, bool) { return m.adbUID, true },
		AppiumStatus:     func(context.Context, string) error { return m.appium },
		IosIdentities:    func(context.Context) ([]ios.Identity, error) { return nil, nil },
		IosDeveloperMode: func(context.Context) ([]DeveloperModeReading, error) { return nil, nil },
	}
}

func (m computer) report() Report { return Diagnose(context.Background(), m.env(), m.outcomes()) }

func told(android, iphone bool) platforms.Decision {
	return platforms.Decision{By: platforms.Told, Android: android, IOS: iphone}
}

var ready = computer{system: "darwin", has: "node npm appium adb", set: told(true, false),
	vars:  map[string]string{"ANDROID_HOME": "/sdk", "JAVA_HOME": "/jdk"},
	files: []string{"/sdk/platform-tools/adb", "/jdk/bin/java", "/sdk/build-tools/35.0.0/apksigner"}}

func TestGoldenScreensOfNewComputers(t *testing.T) {
	for name, m := range map[string]computer{
		"linux-nothing-android":    {system: "linux", set: told(true, false), appium: refused},
		"linux-ubuntu-android":     {system: "linux", has: "apt-get snap", set: told(true, false), appium: refused},
		"windows-nothing-android":  {system: "windows", set: platforms.Decision{By: platforms.System, Android: true}, appium: refused},
		"mac-nothing-both":         {system: "darwin", set: told(true, true), appium: refused},
		"mac-no-android-iphone":    {system: "darwin", has: "node npm brew", set: told(false, true), appium: refused},
		"mac-only-adb-android":     {system: "darwin", has: "brew adb", set: told(true, false), appium: refused},
		"mac-undecided-no-phone":   {system: "darwin", appium: refused},
		"mac-ready-android":        ready,
		"linux-undecided-no-phone": {system: "linux", appium: refused},
	} {
		t.Run(name, func(t *testing.T) { golden(t, "short-"+name+".golden", render(t, m.report(), Options{})) })
	}
}

// A COMPUTER SET UP FOR AN AI TOOL ALONE, adb and a phone, opens with what works and calls nothing "not ready"; every step a run
// needs is still there, said to be a run's. And whatever shows that the computer is for runs keeps the screen it had.
func TestAComputerForAnAIToolAloneIsNotCalledNotReady(t *testing.T) {
	phone := []inventory.Offerable{{ID: "R5CT10ABCDE", Model: "Pixel 8", FormFactor: "phone"}}
	only := computer{system: "darwin", has: "brew adb", appium: refused, phones: phone, files: []string{"/home/ada/Library/Android/sdk/platform-tools/adb"}}
	screen := func(m computer, env Env, why bool) (Report, string) {
		r := Diagnose(context.Background(), env, m.outcomes())
		r.ForAITools(env, m.outcomes())
		return r, render(t, r, Options{Why: why})
	}
	before := only.report()
	r, out := screen(only, only.env(), false)
	golden(t, "short-mac-ai-tool-only.golden", out)
	if !r.RunsUnasked || len(r.Steps) != len(before.Steps) || len(r.Blocking()) != len(before.Blocking()) || ExitCode(r) != ExitCode(before) {
		t.Fatalf("what a run needs has changed: %+v", r.Steps)
	}
	_, why := screen(only, only.env(), true)
	for _, text := range []string{out, why} {
		if !strings.HasPrefix(text, "✓ AI tools: can drive the Android phone here.") || strings.Contains(text, "not ready") || strings.Contains(text, "stop runs") {
			t.Fatalf("it does not open with what works:\n%s", text)
		}
	}
	linux := only
	linux.system, linux.has, linux.set = "linux", "adb apt-get", platforms.Decision{By: platforms.System, Android: true} // nobody chose: it can serve no other
	if r, _ := screen(linux, linux.env(), false); !r.RunsUnasked {
		t.Fatal("a Linux computer nobody chose anything on")
	}

	for name, change := range map[string]func(*computer, *Env){
		"its owner chose":      func(_ *computer, e *Env) { e.Platforms = told(true, false) },
		"the farm said":        func(_ *computer, e *Env) { e.Platforms = platforms.Decision{By: platforms.Farm, Android: true} },
		"it connected before":  func(_ *computer, e *Env) { e.Connected = true },
		"an Appium was named":  func(_ *computer, e *Env) { e.AppiumURL = "http://127.0.0.1:4725" },
		"an Appium answers":    func(_ *computer, e *Env) { e.AppiumStatus = func(context.Context, string) error { return nil } },
		"Appium is installed":  func(m *computer, e *Env) { m.has += " node npm appium"; e.LookPath = m.look },
		"no phone is attached": func(m *computer, _ *Env) { m.phones = nil },
	} {
		m, env := only, only.env()
		change(&m, &env)
		was := Diagnose(context.Background(), env, m.outcomes())
		was.AITools = AIToolsHere(m.outcomes())
		if r, out := screen(m, env, false); r.RunsUnasked || out != render(t, was, Options{}) {
			t.Errorf("%s: this computer is for runs, and its screen changed:\n%s", name, out)
		}
	}
}

// EVERY CHECK THAT STOPS A RUN IS IN A STEP, on every system and every choice, and the steps come in the order each one
// needs the one before: Node.js, Appium, the phone's tools, and Appium started last.
func TestEveryBlockerIsInAStepAndTheStepsAreInOrder(t *testing.T) {
	order := []string{"Node.js", "Appium", "adb", "Android SDK", "Xcode command-line tools", "iOS signing identity", appiumEndpointName}
	seen := 0
	for _, system := range []string{"darwin", "linux", "windows"} {
		for _, set := range []platforms.Decision{{}, told(true, false), told(false, true), told(true, true)} {
			for _, has := range []string{"", "node npm", "node npm appium", "brew", "adb", "node npm appium adb"} {
				r := computer{system: system, has: has, set: set, appium: refused}.report()
				at := map[string]int{}
				for i, s := range r.Steps {
					if s.Title == "" || len(s.Commands) == 0 && s.Note == "" {
						t.Errorf("%s %v %q: a step with nothing to do: %+v", system, set, has, s)
					}
					for _, name := range s.Checks {
						if _, twice := at[name]; !twice {
							at[name] = i
						}
					}
				}
				for _, c := range r.Blocking() {
					seen++
					if _, ok := at[c.Name]; !ok {
						t.Errorf("%s %v %q: %s stops runs and is in no step", system, set, has, c.Name)
					}
				}
				last := -1
				for _, name := range order {
					if i, ok := at[name]; ok {
						if i < last {
							t.Errorf("%s %v %q: %s comes too early: %+v", system, set, has, name, r.Steps)
						}
						last = i
					}
				}
				if len(r.Steps) > 0 && r.Next != "" {
					t.Errorf("%s %v %q: connect is next only when nothing is left to do", system, set, has)
				}
			}
		}
	}
	if seen < 100 {
		t.Fatalf("instrument guard: %d blockers read", seen)
	}
}

// NOBODY ASKED FOR IT AND NONE IS ATTACHED: nothing is called a thing that stops runs, and doctor exits 0.
func TestWithNothingChosenAndNoPhoneNothingStopsARun(t *testing.T) {
	for _, system := range []string{"darwin", "linux", "windows"} {
		r := computer{system: system, appium: refused}.report()
		if len(r.Blocking()) != 0 || len(r.Steps) != 0 || ExitCode(r) != 0 {
			t.Errorf("%s: %d blockers, %d steps, exit %d", system, len(r.Blocking()), len(r.Steps), ExitCode(r))
		}
		full := unwrapped(render(t, r, Options{Why: true}))
		if !strings.Contains(full, "needed only if you test Android phones") {
			t.Errorf("%s: --why says what each missing thing is needed for:\n%s", system, full)
		}
	}
}

// A platform this computer is not for is one line of the screen and nothing else on it.
func TestAPlatformThisComputerIsNotForAppearsOnce(t *testing.T) {
	for _, tc := range []struct {
		m      computer
		absent []string
		name   string
	}{
		{computer{system: "darwin", set: told(true, false), appium: refused}, []string{"iOS", "Xcode", "xcuitest", "WebDriverAgent"}, "iPhone:"},
		{computer{system: "darwin", set: told(false, true), appium: refused}, []string{"adb", "ANDROID_HOME", "uiautomator2", "Java"}, "Android:"},
		{computer{system: "linux", set: told(true, false), appium: refused}, []string{"iOS", "Xcode", "xcuitest", "usbmuxd"}, "iPhone:"},
	} {
		out := render(t, tc.m.report(), Options{})
		if n := strings.Count(out, tc.name); n != 1 {
			t.Errorf("%q is said %d times, want once:\n%s", tc.name, n, out)
		}
		for _, word := range tc.absent {
			if strings.Contains(out, word) {
				t.Errorf("%q has no place on this computer's screen:\n%s", word, out)
			}
		}
	}
}

// A COMMAND IS PRINTED WHOLE, on one line, however narrow the screen: a folded one is copied in halves.
func TestACommandIsNeverFolded(t *testing.T) {
	for _, system := range []string{"darwin", "linux", "windows"} {
		r := computer{system: system, has: "apt-get", set: told(true, true), appium: refused}.report()
		lines := strings.Split(render(t, r, Options{}), "\n")
		for _, s := range r.Steps {
			for _, c := range s.Commands {
				found := false
				for _, line := range lines {
					found = found || strings.TrimSpace(line) == "→ "+c
				}
				if !found {
					t.Errorf("%s: %q is not on a line of its own", system, c)
				}
			}
		}
	}
}

// THE COMMANDS ARE THIS SYSTEM'S: none of another one's is ever shown.
func TestEachSystemIsToldItsOwnCommands(t *testing.T) {
	foreign := map[string]*regexp.Regexp{
		"darwin":  regexp.MustCompile(`winget|setx|snap|apt-get|dnf|bashrc`),
		"linux":   regexp.MustCompile(`winget|setx|brew|zshrc|xcode`),
		"windows": regexp.MustCompile(`brew|zshrc|bashrc|snap|apt-get|export |xcode|sudo`),
	}
	for system, bad := range foreign {
		for _, has := range []string{"", "brew apt-get snap dnf node npm", "brew apt-get snap dnf javac"} {
			for _, s := range (computer{system: system, has: has, set: told(true, system == "darwin"), appium: refused}).report().Steps {
				for _, c := range s.Commands {
					if found := bad.FindString(c); found != "" {
						t.Errorf("%s is told %q", system, c)
					}
				}
			}
		}
	}
}

// Everything ready: the last line is the one next command, whole.
func TestAReadyComputerEndsWithConnect(t *testing.T) {
	out := strings.TrimRight(render(t, ready.report(), Options{}), "\n")
	last := out[strings.LastIndex(out, "\n")+1:]
	if !strings.Contains(last, " connect --appium http://127.0.0.1:4723") {
		t.Fatalf("the last line is connect, got %q in:\n%s", last, out)
	}
	if ExitCode(ready.report()) != 0 {
		t.Fatal("a ready computer exits 0")
	}
}

// An iPhone was chosen and nobody declared a signed WebDriverAgent: no check is at fault, and the computer is not ready.
func TestAChosenIPhoneWithNoSignedAgentIsNotReady(t *testing.T) {
	r := Report{DecidedBy: platforms.Told, Platforms: []PlatformLine{{Platform: inventory.IOS, Readiness: NotReady}}}
	if ExitCode(r) != 1 {
		t.Fatal("not ready exits 1")
	}
}

func TestTheShortGoldensAreAllRead(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "short-*.golden"))
	if len(files) != 10 {
		t.Fatalf("%d short goldens on disk, 10 read by the tests above: %v", len(files), files)
	}
	for _, f := range files {
		if text, _ := os.ReadFile(f); strings.Contains(string(text), "\t") {
			t.Errorf("%s holds a tab", f)
		}
	}
}
