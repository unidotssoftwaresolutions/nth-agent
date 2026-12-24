package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// ── setup-ios FOR AN AI TOOL ─────────────────────────────────────────────────────────────────────────────────────────
//
// Each screen is held whole, as a person reads it. No Xcode, no iPhone and no network: the helper is a stand-in, which also notes what it was
// asked to do, because a screen that asks and does it anyway would read the same.

type standInHelper struct {
	phones   []simhelper.Phone
	teams    []ios.Team
	chosen   string // the team that was chosen before
	notReady error  // nil: the helper is on the iPhone and good

	noPhones, noTeams, noBuild, noStart error
	there                               bool // --remove finds it
	built                               bool // and only has to be put on the iPhone
	olderXcode                          string

	did []string
}

func (h *standInHelper) Phones(context.Context) ([]simhelper.Phone, error) {
	return h.phones, h.noPhones
}
func (h *standInHelper) Teams(context.Context) ([]ios.Team, error) { return h.teams, h.noTeams }
func (h *standInHelper) Chosen(_ simhelper.Phone, teams []ios.Team) (ios.Team, bool) {
	for _, t := range teams {
		if t.ID == h.chosen {
			return t, true
		}
	}
	return ios.Team{}, false
}
func (h *standInHelper) PhoneReady(context.Context, simhelper.Phone) error  { return h.notReady }
func (h *standInHelper) OlderXcode(context.Context, simhelper.Phone) string { return h.olderXcode }
func (h *standInHelper) BuiltForPhone(context.Context, simhelper.Phone, ios.Team) bool {
	return h.built
}
func (h *standInHelper) BuildForPhone(_ context.Context, p simhelper.Phone, t ios.Team) error {
	h.did = append(h.did, "build for "+p.Name+" as "+t.Name)
	return h.noBuild
}
func (h *standInHelper) TryOnPhone(_ context.Context, p simhelper.Phone) error {
	h.did = append(h.did, "start on "+p.Name)
	return h.noStart
}
func (h *standInHelper) TakeOffPhone(_ context.Context, p simhelper.Phone) (bool, error) {
	h.did = append(h.did, "take off "+p.Name)
	return h.there, h.noStart
}

var (
	adas = simhelper.Phone{UDID: "00008140-0000C0FFEE0000A1", Name: "Ada's iPhone", IOS: "27.2", Trusts: true, DeveloperMode: true}
	olds = simhelper.Phone{UDID: "00008110-0000C0FFEE0000B2", Name: "Ada's old iPhone", IOS: "18.1", Trusts: true, DeveloperMode: true}
	paid = ios.Team{ID: "TEAM7QZ4X2", Name: "Ada Lovelace"}
	free = ios.Team{ID: "CERT8KD3M1", Name: "Ada Lovelace (Personal Team)", Free: true}
)

// setsUp is an iPhone that has everything and no helper yet.
func setsUp() *standInHelper {
	return &standInHelper{phones: []simhelper.Phone{adas}, teams: []ios.Team{paid}, notReady: &simhelper.NotSetUp{Says: "not yet"}}
}

// typed runs the command line as a person types it, with their answers, and gives back both outputs as they come.
func typed(t *testing.T, h *standInHelper, answers string, args ...string) (screen string, code int) {
	t.Helper()
	helper, holds, system := setupHelper, setupHolds, setupSystem
	t.Cleanup(func() { setupHelper, setupHolds, setupSystem = helper, holds, system })
	setupHelper = func() iPhoneHelper { return h }
	setupHolds = func(string) (func(), error) {
		h.did = append(h.did, "hold")
		return func() { h.did = append(h.did, "let go") }, nil
	}
	setupSystem = "darwin"
	var out strings.Builder
	code = run(append([]string{"setup-ios"}, args...), strings.NewReader(answers), &out, &out)
	return out.String(), code
}

// noOldSettings: this computer's own environment has no say in a test.
func noOldSettings(t *testing.T) {
	for _, name := range []string{"NTH_AGENT_IOS_TEAM_ID", "NTH_AGENT_IOS_WDA_BUNDLE_ID", "NTH_AGENT_IOS_SIGNING_ID"} {
		t.Setenv(name, "")
	}
}

const (
	thePlan = `This puts a small helper app on Ada's iPhone, so that your AI tool can see and touch its screen.
It is built here with your Xcode and signed by your Apple team, Ada Lovelace. Apple adds this iPhone to that team.
Only this Mac can reach it, over the cable. It stays on the iPhone and runs only while it is used.
To take it off again: npx nthcase-agent@latest setup-ios --remove

`
	lasts    = "With a free Apple account this lasts 7 days after it was built. Then run this again.\n"
	theBuild = `Building the helper app. The first time takes about a minute.
If macOS asks for the "login" keychain password, type the one you log in to this Mac with and press Always Allow.
It may ask several times. That does not mean the password was wrong.
`
	signIn = "Apple lets only signed apps on an iPhone, and Xcode is not ready to sign one. In Xcode, open Settings > Apple Accounts (Accounts in an older Xcode) " +
		"and add your Apple account, if it is not there; a free one works. Choose it, press Manage Certificates, then + and Apple Development. Then run this again.\n"
	theWork = "\n" + theBuild + `Starting it once on Ada's iPhone, to check.

Done. Now ask your AI tool: What is on my iPhone's screen?
`
)

func TestSetupIosPutsTheHelperOnAnIPhone(t *testing.T) {
	noOldSettings(t)
	good := []string{"hold", "build for Ada's iPhone as Ada Lovelace", "start on Ada's iPhone", "let go"}
	step := &simhelper.Step{Says: "Ada's iPhone is locked. Unlock it."}
	for _, c := range []struct {
		name    string
		change  func(*standInHelper)
		answers string
		args    []string
		screen  string
		code    int
		did     []string
	}{
		{name: "yes", answers: "yes\n", screen: thePlan + "Type yes to go on: " + theWork, did: good},
		{name: "--yes", args: []string{"--yes"}, screen: thePlan + theWork, did: good},
		{name: "no", answers: "no\n", screen: thePlan + "Type yes to go on: \nNothing was done.\n", code: exitMistake},
		{name: "no answer", screen: thePlan + "Type yes to go on: \nNothing was done.\n", code: exitMistake},
		{name: "again", change: func(h *standInHelper) { h.notReady, h.chosen = nil, paid.ID },
			screen: "The helper app is on Ada's iPhone already.\nStarting it once on Ada's iPhone, to check.\n" + theWork[strings.Index(theWork, "\nDone."):],
			did:    []string{"hold", "start on Ada's iPhone", "let go"}},
		{name: "again, and another team is chosen no more", change: func(h *standInHelper) { h.notReady, h.chosen = nil, "GONE000000" },
			args: []string{"--yes"}, screen: thePlan + theWork, did: good},
		{name: "built already", change: func(h *standInHelper) { h.built = true }, args: []string{"--yes"},
			screen: thePlan + strings.Replace(theWork, theBuild, "", 1), did: good},
		{name: "a free account", change: func(h *standInHelper) { h.teams = []ios.Team{free} }, args: []string{"--yes"},
			screen: strings.Replace(thePlan, "Ada Lovelace", "Ada Lovelace (free)", 1) + theWork + lasts,
			did:    []string{"hold", "build for Ada's iPhone as Ada Lovelace (Personal Team)", "start on Ada's iPhone", "let go"}},
		{name: "again, with a free account", change: func(h *standInHelper) { h.teams, h.notReady, h.chosen = []ios.Team{free}, nil, free.ID },
			screen: "The helper app is on Ada's iPhone already.\nStarting it once on Ada's iPhone, to check.\n" + theWork[strings.Index(theWork, "\nDone."):] + lasts,
			did:    []string{"hold", "start on Ada's iPhone", "let go"}},
		{name: "again, with a free account, and it did not start", change: func(h *standInHelper) {
			h.teams, h.notReady, h.chosen, h.noStart = []ios.Team{free}, nil, free.ID, step
		},
			screen: "The helper app is on Ada's iPhone already.\nStarting it once on Ada's iPhone, to check.\n\n" + step.Says + " Then run this again.\n", code: 1,
			did: []string{"hold", "start on Ada's iPhone", "let go"}},
		{name: "several iPhones", change: func(h *standInHelper) { h.phones = []simhelper.Phone{olds, adas} }, answers: "2\nyes\n",
			screen: "More than one iPhone is connected:\n  1. Ada's old iPhone\n  2. Ada's iPhone\nType the number of the one to set up: \n" + thePlan + "Type yes to go on: " + theWork, did: good},
		{name: "several of one name", change: func(h *standInHelper) {
			same := olds
			same.Name = adas.Name
			h.phones = []simhelper.Phone{same, adas}
		}, answers: "2\nno\n",
			screen: "More than one iPhone is connected:\n  1. Ada's iPhone (iOS 18.1, its id ends in 00B2)\n  2. Ada's iPhone (iOS 27.2, its id ends in 00A1)\nType the number of the one to set up: \n" + thePlan + "Type yes to go on: \nNothing was done.\n", code: exitMistake},
		{name: "several iPhones, and no such number", change: func(h *standInHelper) { h.phones = []simhelper.Phone{olds, adas} }, answers: "3\nyes\n",
			screen: "More than one iPhone is connected:\n  1. Ada's old iPhone\n  2. Ada's iPhone\nType the number of the one to set up: \nNothing was done.\n", code: exitMistake},
		{name: "several iPhones and nobody to ask", change: func(h *standInHelper) { h.phones = []simhelper.Phone{olds, adas} }, args: []string{"--yes"},
			screen: "More than one iPhone is connected. Leave only the one to set up, or name it with --udid. Then run this again.\n", code: 1},
		{name: "several iPhones and one named", change: func(h *standInHelper) { h.phones = []simhelper.Phone{olds, adas} },
			args: []string{"--yes", "--udid", strings.ToLower(adas.UDID)}, screen: thePlan + theWork, did: good},
		{name: "another one named", args: []string{"--udid", olds.UDID},
			screen: "That iPhone is not connected to this Mac. Connect it with its cable and unlock it. Then run this again.\n", code: 1},
		{name: "several teams", change: func(h *standInHelper) { h.teams = []ios.Team{paid, free} }, answers: "1\nyes\n",
			screen: "Xcode has more than one Apple team:\n  1. Ada Lovelace\n  2. Ada Lovelace (free)\nType the number of the one to sign with: \n" + thePlan + "Type yes to go on: " + theWork, did: good},
		{name: "several teams, and one was chosen before", change: func(h *standInHelper) { h.teams, h.chosen = []ios.Team{free, paid}, paid.ID },
			answers: "yes\n", screen: thePlan + "Type yes to go on: " + theWork, did: good},
		{name: "several teams and nobody to ask", change: func(h *standInHelper) { h.teams = []ios.Team{paid, free} }, args: []string{"--yes"},
			screen: "Xcode has more than one Apple team. Run this once without --yes to choose one; it is remembered.\n", code: 1},
		{name: "no iPhone", change: func(h *standInHelper) { h.noPhones = step }, screen: step.Says + " Then run this again.\n", code: 1},
		{name: "an iPhone too old", change: func(h *standInHelper) { h.phones[0].IOS = "16.7.2" },
			screen: "Ada's iPhone has iOS 16.7.2, and this needs iOS 17 or later. Update it in Settings > General > Software Update, or use another iPhone. Then run this again.\n", code: 1},
		{name: "no team", change: func(h *standInHelper) { h.noTeams = simhelper.NoAccount() },
			screen: signIn, code: 1},
		{name: "an Xcode older than the iPhone, and it is said before the question", change: func(h *standInHelper) { h.olderXcode = "26.1" }, answers: "no\n",
			screen: thePlan + "Your Xcode is made for iOS 26.1, and Ada's iPhone has iOS 27.2, so the app may not start there.\nIf you can, update Xcode in the App Store first.\n\n" +
				"Type yes to go on: \nNothing was done.\n", code: exitMistake},
		{name: "an older Xcode refuses nobody", change: func(h *standInHelper) { h.olderXcode = "26.1" }, args: []string{"--yes"}, did: good,
			screen: thePlan + "Your Xcode is made for iOS 26.1, and Ada's iPhone has iOS 27.2, so the app may not start there.\nIf you can, update Xcode in the App Store first.\n\n" + theWork},
		{name: "Xcode has not downloaded what it builds with", change: func(h *standInHelper) { h.noBuild = &simhelper.Step{Says: "Download it."} }, args: []string{"--yes"},
			screen: thePlan + theWork[:strings.Index(theWork, "Starting")] + "Download it. Then run this again.\n", code: 1,
			did: []string{"hold", "build for Ada's iPhone as Ada Lovelace", "let go"}},
		{name: "locked at the start", change: func(h *standInHelper) { h.noStart = step }, args: []string{"--yes"},
			screen: thePlan + theWork[:strings.Index(theWork, "\nDone.")] + "\n" + step.Says + " Then run this again.\n", code: 1, did: good},
		{name: "the build failed", change: func(h *standInHelper) { h.noBuild = &simhelper.BuildFailed{Reason: "no such module 'XCTest'"} }, args: []string{"--yes"},
			screen: thePlan + theWork[:strings.Index(theWork, "Starting")] + "\nYour Xcode could not build the helper app. It said:\n  no such module 'XCTest'\nOpen Xcode once and accept anything it asks. Then run this again.\n", code: 1,
			did: []string{"hold", "build for Ada's iPhone as Ada Lovelace", "let go"}},
		{name: "the build failed, and the team was read from a certificate", args: []string{"--yes"}, code: 1, change: func(h *standInHelper) {
			h.teams[0].Guessed, h.noBuild = true, &simhelper.BuildFailed{Reason: "No Account for Team"}
		},
			screen: thePlan + theWork[:strings.Index(theWork, "Starting")] + "\nYour Xcode could not build the helper app. It said:\n  No Account for Team\n" +
				signIn,
			did: []string{"hold", "build for Ada's iPhone as Ada Lovelace", "let go"}},
		{name: "anything else", change: func(h *standInHelper) { h.noStart = errors.New("the cable is out, says 00008140-0000C0FFEE0000A1") }, args: []string{"--yes"},
			screen: thePlan + theWork[:strings.Index(theWork, "\nDone.")] + "\nThis did not work: the cable is out, says an iPhone\nPull the cable out and connect it again. Then run this again.\n", code: 1, did: good},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := setsUp()
			if c.change != nil {
				c.change(h)
			}
			screen, code := typed(t, h, c.answers, c.args...)
			if screen != c.screen {
				t.Errorf("a person reads:\n%s\nand should read:\n%s", screen, c.screen)
			}
			if code != c.code || strings.Join(h.did, ", ") != strings.Join(c.did, ", ") {
				t.Errorf("exit %d after %q, and it should be %d after %q", code, h.did, c.code, c.did)
			}
			if strings.Contains(screen, paid.ID) || strings.Contains(screen, free.ID) || strings.Contains(strings.ToUpper(screen), adas.UDID) {
				t.Errorf("a team's or an iPhone's id is on the screen:\n%s", screen)
			}
		})
	}
}

// WHICH TEAM IS FREE IS WHAT XCODE'S OWN MARK SAYS, and no word in its name: Xcode may write that in any language, and a person may call a paid team so.
func TestATeamIsCalledFreeOnce(t *testing.T) {
	for _, c := range []struct {
		name string
		free bool
		want string
	}{
		{"Ada Lovelace (Personal Team)", true, "Ada Lovelace (free)"},
		{"Ada Lovelace (Kişisel Ekip)", true, "Ada Lovelace (free)"},
		{"エイダ（個人用チーム）", true, "エイダ (free)"},
		{"Ada (Countess) Lovelace (Personal Team)", true, "Ada (Countess) Lovelace (free)"},
		{"Ada Lovelace", true, "Ada Lovelace (free)"},
		{"(Personal Team)", true, "(Personal Team) (free)"},
		{"Ada)", true, "Ada) (free)"},
		{"Ada Lovelace (Personal Team)", false, "Ada Lovelace (Personal Team)"},
		{"Analytical Engines (UK)", false, "Analytical Engines (UK)"},
	} {
		if got := teamCalled(ios.Team{Name: c.name, Free: c.free}); got != c.want {
			t.Errorf("%s, free %v: %s, want %s", c.name, c.free, got, c.want)
		}
	}
}

func TestSetupIosTakesTheHelperOffAgain(t *testing.T) {
	noOldSettings(t)
	off := []string{"hold", "take off Ada's iPhone", "let go"}
	for _, c := range []struct {
		name   string
		change func(*standInHelper)
		args   []string
		screen string
		code   int
		did    []string
	}{
		{name: "it was there", change: func(h *standInHelper) { h.there = true },
			screen: "The helper app is off Ada's iPhone.\nAt Apple, this iPhone stays in your team's list of devices, and for some teams the helper app's name stays too. Neither does anything by itself.\n", did: off},
		{name: "it was not", screen: "The helper app is not on Ada's iPhone. Nothing was done.\n", did: off},
		{name: "no iPhone", change: func(h *standInHelper) { h.noPhones = &simhelper.Step{Says: "No iPhone."} }, screen: "No iPhone. Then run this again.\n", code: 1},
		{name: "beside an old setting", args: []string{"--ios-team-id", paid.ID}, code: exitMistake,
			screen: "setup-ios --remove takes the AI tool's helper app off an iPhone, and only --udid goes with it.\n"},
	} {
		h := setsUp()
		if c.change != nil {
			c.change(h)
		}
		screen, code := typed(t, h, "", append([]string{"--remove"}, c.args...)...)
		if screen != c.screen || code != c.code || strings.Join(h.did, ", ") != strings.Join(c.did, ", ") {
			t.Errorf("%s: exit %d after %q:\n%s", c.name, code, h.did, screen)
		}
	}

	// The old settings of connect may stand in the environment for good: they do not keep the helper on an iPhone.
	t.Setenv("NTH_AGENT_IOS_TEAM_ID", paid.ID)
	t.Setenv("NTH_AGENT_IOS_WDA_BUNDLE_ID", "com.example.WebDriverAgentRunner")
	h := setsUp()
	if _, code := typed(t, h, "", "--remove"); code != 0 || len(h.did) != 3 {
		t.Errorf("with the old settings in the environment: exit %d after %q", code, h.did)
	}
}

func TestSetupIosWaitsForAnIPhoneSomebodyElseUses(t *testing.T) {
	noOldSettings(t)
	h := setsUp()
	typed(t, h, "") // puts the seams
	setupHolds = func(string) (func(), error) { return nil, state.ErrPhoneHeld }
	for _, args := range [][]string{{"--yes"}, {"--remove"}} {
		h.did = nil
		var out strings.Builder
		if code := run(append([]string{"setup-ios"}, args...), strings.NewReader(""), &out, &out); code != 1 || len(h.did) != 0 ||
			!strings.HasSuffix(out.String(), "Another program is using Ada's iPhone: connect, or an AI tool. Close it. Then run this again.\n") {
			t.Errorf("%q: exit %d after %q:\n%s", args, code, h.did, out.String())
		}
	}
}

// NOBODY WHO USES setup-ios TODAY GETS ANOTHER RESULT: any of the old settings, wherever it stands, and the old way answers as it did.
func TestAnyOldSettingIsTheOldSetup(t *testing.T) {
	const needs = "setup-ios needs your Apple team id and the WebDriverAgent bundle id "
	for _, c := range []struct {
		name string
		env  map[string]string
		args []string
	}{
		{"the team alone", nil, []string{"--ios-team-id", paid.ID}},
		{"the bundle id alone", nil, []string{"--ios-wda-bundle-id", "com.example.WebDriverAgentRunner"}},
		{"the team alone, in the environment", map[string]string{"NTH_AGENT_IOS_TEAM_ID": paid.ID}, nil},
		{"the bundle id alone, in the environment", map[string]string{"NTH_AGENT_IOS_WDA_BUNDLE_ID": "com.example.WebDriverAgentRunner"}, nil},
		{"a signing identity", nil, []string{"--ios-signing-id", "Apple Development"}},
		{"a project", nil, []string{"--wda-project", "WebDriverAgent.xcodeproj"}},
		{"a place to build in", nil, []string{"--derived-data-path", "dd"}},
	} {
		noOldSettings(t)
		for name, value := range c.env {
			t.Setenv(name, value)
		}
		h := setsUp()
		if screen, code := typed(t, h, "yes\n", append(c.args, "--yes")...); code != exitMistake || !strings.HasPrefix(screen, needs) || len(h.did) != 0 {
			t.Errorf("%s: exit %d after %q:\n%s", c.name, code, h.did, screen)
		}
	}
	// Both, and the old plan is what is shown.
	noOldSettings(t)
	t.Setenv("NTH_AGENT_IOS_TEAM_ID", paid.ID)
	t.Setenv("NTH_AGENT_IOS_WDA_BUNDLE_ID", "com.example.WebDriverAgentRunner")
	h := setsUp()
	screen, code := typed(t, h, "no\n", "--udid", adas.UDID, "--wda-project", "WebDriverAgent.xcodeproj", "--derived-data-path", "dd")
	if code != exitMistake || !strings.Contains(screen, "REGISTER THIS PHONE") || len(h.did) != 0 {
		t.Errorf("both, in the environment: exit %d after %q:\n%s", code, h.did, screen)
	}
}

func TestOnlyAMacSetsUpAnIPhone(t *testing.T) {
	noOldSettings(t)
	h := setsUp()
	h.noPhones = simhelper.NeedsAMac()
	if screen, code := typed(t, h, ""); code != 1 || screen != "Only a Mac can set up an iPhone. Do this on a Mac.\n" {
		t.Errorf("exit %d:\n%s", code, screen)
	}
}

func TestTheCommandDoctorNamesIsTheOneThatSetsUpAnIPhone(t *testing.T) {
	noOldSettings(t)
	if got := setupForAITools(); got != "npx nthcase-agent@latest setup-ios" {
		t.Errorf("%s", got)
	}
	t.Setenv("NTH_AGENT_IOS_TEAM_ID", paid.ID)
	if got := setupForAITools(); got != "env -u NTH_AGENT_IOS_TEAM_ID npx nthcase-agent@latest setup-ios" {
		t.Errorf("%s", got)
	}
}
