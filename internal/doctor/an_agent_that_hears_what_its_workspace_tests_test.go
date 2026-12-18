package doctor

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// ── AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS: doctor on computers whose farm said which phones the workspace tests, and
// on ones whose Android phones another account holds ──────────────────────────────────────────────────────────────────

func heard(p ...inventory.Platform) platforms.Heard {
	return platforms.Heard{Platforms: p, At: time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)}
}

// farmed is m set by the farm's word.
func farmed(m computer, p ...inventory.Platform) computer {
	m.heard = heard(p...)
	m.set = m.heard.Decision()
	return m
}

const droid, apple = inventory.Android, inventory.IOS

var anIPhone = []inventory.Offerable{{ID: "00008130-0000c0ffee0000c3", Model: "iPhone 15"}}

func withApple(m computer) computer { m.apples = anIPhone; return m }

func chose(m computer, set platforms.Decision, said ...inventory.Platform) computer {
	m.set, m.heard = set, heard(said...)
	return m
}

func heldBy(m computer, uid int, appium error) computer {
	m.adbUID, m.appium = uid, appium
	return m
}

func onLinux(m computer) computer { m.system = "linux"; return m }

var theirAppium = &localconn.NotThisAccount{What: "your Appium", Address: "127.0.0.1:4723", UID: 1002, Found: true}

func hearingComputers() map[string]computer {
	return map[string]computer{
		"mac-farm-android":              farmed(ready, droid),
		"mac-farm-android-iphone-there": farmed(withApple(ready), droid),
		"mac-farm-both":                 farmed(ready, droid, apple),
		"linux-farm-ios":                farmed(onLinux(ready), apple),
		"linux-farm-both":               farmed(computer{system: "linux", appium: refused}, droid, apple),
		"mac-chose-iphone-farm-android": chose(ready, told(false, true), droid),
		"mac-chose-android-farm-both":   chose(ready, told(true, false), droid, apple),
		"mac-adb-of-another-account":    heldBy(ready, 1002, theirAppium),
		"windows-adb-of-another":        heldBy(computer{system: "windows", has: ready.has, vars: ready.vars, files: ready.files, set: told(true, false)}, 1002, nil),
	}
}

func TestGoldenScreensOfComputersThatHeardTheFarm(t *testing.T) {
	computers := hearingComputers()
	for name, m := range computers {
		t.Run(name, func(t *testing.T) { golden(t, "heard-"+name+".golden", render(t, m.report(), Options{})) })
	}
	if files, _ := filepath.Glob(filepath.Join("testdata", "heard-*.golden")); len(files) != len(computers) {
		t.Fatalf("%d goldens on disk, %d read here: %v", len(files), len(computers), files)
	}
}

// THE FARM'S WORD DECIDES WHAT IS ASKED FOR, AND NEVER WHAT IS LOOKED FOR: an iPhone attached to a computer whose workspace
// tests Android phones is still seen, its needs stop nothing, and no step asks for Xcode.
func TestWhatAnAttachedPhoneOfAnotherKindNeedsStopsNothing(t *testing.T) {
	r := farmed(withApple(ready), droid).report()
	if len(r.Blocking()) != 0 || len(r.Steps) != 0 || ExitCode(r) != 0 || r.Next == "" {
		t.Fatalf("ready for what its workspace tests: %d blockers, steps %+v, exit %d", len(r.Blocking()), r.Steps, ExitCode(r))
	}
	if !strings.Contains(render(t, r, Options{}), "iPhone: attached, and not needed — your workspace tests Android phones") {
		t.Fatalf("the attached iPhone is still said:\n%s", render(t, r, Options{}))
	}
	both := farmed(withApple(ready), droid, apple).report()
	if len(both.Steps) == 0 || ExitCode(both) != 1 {
		t.Fatal("instrument: the same computer is not ready for a workspace that tests iPhones too")
	}
}

// HARD LIMIT: THE FARM'S WORD NEVER BRINGS IPHONE CHECKS TO LINUX OR WINDOWS. "iPhone: needs a Mac" is one quiet line, and
// every iPhone check there is one this computer does not need.
func TestTheFarmsWordNeverBringsIPhoneChecksOffAMac(t *testing.T) {
	for _, system := range []string{"linux", "windows"} {
		for _, said := range [][]inventory.Platform{{apple}, {droid, apple}} {
			r := farmed(computer{system: system, appium: refused}, said...).report()
			for _, c := range r.Checks {
				if c.Platform == apple && c.State != NotRequired {
					t.Errorf("%s, farm %v: %s is %s", system, said, c.Name, c.State)
				}
			}
			out := render(t, r, Options{})
			if n := strings.Count(out, "iPhone: needs a Mac"); n != 1 {
				t.Errorf("%s, farm %v: said %d times:\n%s", system, said, n, out)
			}
			for _, word := range []string{"xcuitest", "Xcode", "WebDriverAgent", "iPhone driver"} {
				if strings.Contains(out, word) {
					t.Errorf("%s, farm %v: %q on the screen:\n%s", system, said, word, out)
				}
			}
			if len(said) == 1 && (len(r.Steps) != 0 || ExitCode(r) != 0) {
				t.Errorf("%s: a workspace that tests iPhones asks nothing of a computer that cannot: %+v", system, r.Steps)
			}
		}
	}
}

// HARD LIMIT: A PERSON'S CHOICE IS NEVER OVERRIDDEN, and what the farm said is in --json and --why beside it.
func TestAChoiceStandsBesideTheFarmsWord(t *testing.T) {
	r := chose(ready, told(false, true), droid).report()
	if r.DecidedBy != platforms.Told || r.Platforms[0].Readiness != NotForThis || r.Platforms[1].Readiness == NotForThis {
		t.Fatalf("set for iPhones, as chosen: %s %+v", r.DecidedBy, r.Platforms)
	}
	var machine bytes.Buffer
	if err := JSON(&machine, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"decidedBy": "you"`, `"heardAt": "2026-12-18T09:30:00Z"`, `"workspace"`} {
		if !strings.Contains(machine.String(), want) {
			t.Errorf("--json holds %s", want)
		}
	}
	if full := unwrapped(render(t, r, Options{Why: true})); !strings.Contains(full, "your workspace tests Android phones (the farm said so on 18 December 2026, 09:30 UTC); what this computer is set for is your own choice, and it stands") {
		t.Errorf("--why says both:\n%s", full)
	}

	// A DIFFERENCE IS ON THE SHORT SCREEN ONLY WHEN NO TEST OF THE WORKSPACE COULD RUN HERE.
	if text := unwrapped(render(t, r, Options{})); !strings.Contains(text, "set for iPhones. Your workspace tests Android phones. To change it:") {
		t.Errorf("a choice that covers none of it is said:\n%s", text)
	}
	if text := render(t, chose(ready, told(true, false), droid, apple).report(), Options{}); strings.Contains(text, "our workspace") {
		t.Errorf("a smaller difference is --why's to say:\n%s", text)
	}
	var quiet bytes.Buffer
	if err := JSON(&quiet, ready.report()); err != nil || strings.Contains(quiet.String(), `"workspace"`) {
		t.Errorf("a farm that did not say is not in --json: %v\n%s", err, quiet.String())
	}
}

func TestJSONNamesTheFarmAsWhatDecided(t *testing.T) {
	var machine bytes.Buffer
	if err := JSON(&machine, farmed(ready, droid).report()); err != nil || !strings.Contains(machine.String(), `"decidedBy": "farm"`) {
		t.Fatalf("%v\n%s", err, machine.String())
	}
}

// ── ANOTHER ACCOUNT'S adb ────────────────────────────────────────────────────────────────────────────────────────────

// STOPPING IT IS THE LAST THING SAID, with what it costs on the line before the command, on every system.
func TestAnotherAccountsAdbIsExplainedAndStoppingItComesLast(t *testing.T) {
	for system, find := range map[string]string{"darwin": "id -un 1002", "linux": "getent passwd 1002", "windows": "Get-Process -IncludeUserName"} {
		m := heldBy(computer{system: system, has: ready.has, vars: ready.vars, files: ready.files, set: told(true, false)}, 1002, nil)
		r := m.report()
		titles := 0
		for _, s := range r.Steps {
			if s.Title == "Another account on this computer is using its Android phones" {
				titles++
			}
		}
		if titles != 1 {
			t.Fatalf("%s: one step, in plain words: %+v", system, r.Steps)
		}
		out := render(t, r, Options{})
		last := -1
		for _, part := range []string{find, "If it is yours", "stop it there", "somebody else's: ask them", "Careful: it ends whatever that account is running", "→ adb kill-server"} {
			at := strings.Index(out, part)
			if at <= last {
				t.Errorf("%s: %q is missing or out of order:\n%s", system, part, out)
			}
			last = at
		}
		if strings.Contains(out, "uid") || strings.Contains(out, "127.0.0.1:5037") {
			t.Errorf("%s: the account's number and the address are details:\n%s", system, out)
		}
		var machine bytes.Buffer
		_ = JSON(&machine, r)
		if !strings.Contains(machine.String(), "uid 1002") || !strings.Contains(machine.String(), "127.0.0.1:5037") {
			t.Errorf("%s: --json keeps every fact", system)
		}
	}
}

// An account nobody could name is a step too, with the command that needs an administrator, and never a guess at whose it is.
func TestAnAdbNobodyCanNameIsNotCalledAnotherAccounts(t *testing.T) {
	m := heldBy(ready, 1002, nil)
	env := m.env()
	env.AdbServerOwner = nil
	if steps := stepsFor(env, []Check{adbServer(env)}, nil); len(steps) != 0 {
		t.Fatalf("a system that cannot tell has nothing to do about it: %+v", steps)
	}
	m.adbUID = 0 // the kernel says root, which on a Mac stands for anybody
	env = m.env()
	env.DialTimeout = heldBy(ready, 1002, nil).env().DialTimeout
	c := adbServer(env)
	if c.State == Satisfied {
		t.Skip("root's server is this account's to use on this system")
	}
	steps := stepsFor(env, []Check{c}, nil)
	if len(steps) != 1 || strings.Contains(steps[0].Title, "Another account") || !strings.HasPrefix(steps[0].Ways[0].Command, "sudo lsof") {
		t.Fatalf("%+v", steps)
	}
}

// ── EVERY BLOCKER HAS A PLAIN TITLE ──────────────────────────────────────────────────────────────────────────────────

// checkNames is every check name this package writes, read from its source. A name ending in a space is a prefix.
func checkNames(t *testing.T) []string {
	t.Helper()
	files, _ := filepath.Glob("*.go")
	seen, constants := map[string]bool{}, map[string]string{}
	var parsed []*ast.File
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, f)
		ast.Inspect(f, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, name := range spec.Names {
					if i < len(spec.Values) {
						if l, ok := spec.Values[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
							constants[name.Name], _ = strconv.Unquote(l.Value)
						}
					}
				}
			}
			return true
		})
	}
	for _, f := range parsed {
		ast.Inspect(f, func(n ast.Node) bool {
			literal, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if kind, named := literal.Type.(*ast.Ident); literal.Type != nil && (!named || kind.Name != "Check") {
				return true
			}
			for _, element := range literal.Elts {
				kv, ok := element.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if key, ok := kv.Key.(*ast.Ident); !ok || key.Name != "Name" {
					continue
				}
				value := kv.Value
				if b, ok := value.(*ast.BinaryExpr); ok {
					value = b.X
				}
				switch v := value.(type) {
				case *ast.BasicLit:
					name, _ := strconv.Unquote(v.Value)
					seen[name] = true
				case *ast.Ident:
					if constants[v.Name] != "" {
						seen[constants[v.Name]] = true
					}
				}
			}
			return true
		})
	}
	var names []string
	for name := range seen {
		names = append(names, name)
	}
	return names
}

// THE CENSUS, like WhatItStops': a check that can stop a run and has no title of its own would be shown by its name.
func TestEveryBlockerHasItsOwnPlainTitle(t *testing.T) {
	if title := TitleOf(Check{Name: "a check nobody named"}); title != "" {
		t.Fatalf("instrument: a check with no title must read as one: %q", title)
	}
	names := checkNames(t)
	if len(names) < 16 {
		t.Fatalf("instrument: only %d check names read: %v", len(names), names)
	}
	for _, name := range names {
		if name == appiumLogLevelName {
			continue // it never stops a run (appium_log.go), and has a sentence of its own (look)
		}
		c := Check{Name: name, State: Missing, Detail: "what was found"}
		if strings.HasSuffix(name, " ") {
			c.Name += "x"
		}
		title := TitleOf(c)
		if title == "" {
			t.Errorf("%q stops runs and has no title (stops.go)", name)
		}
		s := ownStep(c)
		if strings.Contains(s.Title, c.Detail) || strings.HasPrefix(s.Title, strings.TrimSpace(name)+":") {
			t.Errorf("%q: the title is the check's name and detail: %q", name, s.Title)
		}
		if !strings.Contains(s.Why, c.Detail) {
			t.Errorf("%q: what was found is not lost: %q", name, s.Why)
		}
	}
}

// No step of any made-up computer is titled by a check's name and its detail, or by its raw facts.
func TestNoStepIsTitledWithRawFacts(t *testing.T) {
	seen := 0
	for name, m := range hearingComputers() {
		r := m.report()
		for _, s := range withEveryStop(r) {
			seen++
			for _, c := range r.Checks {
				if strings.HasPrefix(s.Title, c.Name+":") || c.Detail != "" && strings.Contains(s.Title, c.Detail) {
					t.Errorf("%s: %q", name, s.Title)
				}
			}
			if strings.Contains(s.Title, "uid") || strings.Contains(s.Title, "127.0.0.1") {
				t.Errorf("%s: %q", name, s.Title)
			}
		}
	}
	if seen < 8 {
		t.Fatalf("instrument: %d steps read", seen)
	}
}
