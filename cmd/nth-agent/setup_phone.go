package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

// ── setup-ios FOR AN AI TOOL: THE HELPER APP ON A REAL IPHONE ────────────────────────────────────────────────────────
//
// Without any of its old settings, setup-ios puts the helper app an AI tool uses (internal/simhelper) on an iPhone. With one of them, given or in
// the environment, it builds Appium's WebDriverAgent for connect as it always did (setup.go).
//
// A person is told ONE thing to do at a time, and the command is run again after it. What it is about to do is said in full and answered with
// yes before anything is built, and it is done only once the helper has started on the iPhone and answered.

// iPhoneHelper is the helper app on real iPhones (simhelper.Helper).
type iPhoneHelper interface {
	Phones(ctx context.Context) ([]simhelper.Phone, error)
	Teams(ctx context.Context) ([]ios.Team, error)
	Chosen(p simhelper.Phone, teams []ios.Team) (ios.Team, bool)
	PhoneReady(ctx context.Context, p simhelper.Phone) error
	OlderXcode(ctx context.Context, p simhelper.Phone) (madeFor string)
	BuiltForPhone(ctx context.Context, p simhelper.Phone, team ios.Team) bool
	BuildForPhone(ctx context.Context, p simhelper.Phone, team ios.Team) error
	TryOnPhone(ctx context.Context, p simhelper.Phone) error
	TakeOffPhone(ctx context.Context, p simhelper.Phone) (found bool, err error)
}

// TEST SEAMS: the helper, and the claim on a phone that connect and an AI tool's session take too.
var (
	setupHelper = func() iPhoneHelper { return simulatorHelper() }
	setupHolds  = state.HoldPhone
)

// theOldBuildsOwn are the flags that mean nothing to the helper app.
var theOldBuildsOwn = []string{"--ios-team-id", "--ios-wda-bundle-id", "--ios-signing-id", "--wda-project", "--derived-data-path"}

// asksForTheOldBuild: one old setting is enough. Somebody who gave it means that build, and is told there what is missing, as before. A signing
// identity in the environment is the exception: it is for connect, and names no build by itself.
func asksForTheOldBuild(inv *invocation, team, bundleID string) bool {
	return team != "" || bundleID != "" || hasAny(inv, theOldBuildsOwn)
}

func hasAny(inv *invocation, flags []string) bool {
	for _, flag := range flags {
		if len(inv.Values[flag]) > 0 {
			return true
		}
	}
	return false
}

// setupForAITools is the command that puts the helper app on an iPhone, as it has to be typed here: where the environment holds connect's own
// iPhone settings, setup-ios would build for connect, so it is run without them.
func setupForAITools() string {
	without := ""
	for _, name := range []string{"NTH_AGENT_IOS_TEAM_ID", "NTH_AGENT_IOS_WDA_BUNDLE_ID"} {
		if os.Getenv(name) != "" {
			without += "-u " + name + " "
		}
	}
	if without != "" {
		return "env " + without + command.Line("setup-ios")
	}
	return command.Line("setup-ios")
}

// setup is one run of the command.
type setup struct {
	helper iPhoneHelper
	in     *bufio.Reader // one for all the questions: a second reader would miss what the first has read ahead
	out    io.Writer
	errOut io.Writer
	yes    bool
}

func runSetupPhone(inv *invocation, stdin io.Reader, stdout, stderr io.Writer) int {
	s := setup{helper: setupHelper(), in: bufio.NewReader(stdin), out: stdout, errOut: stderr, yes: inv.Bools["--yes"]}
	phone, code := s.phone(inv.first("--udid"))
	if code >= 0 {
		return code
	}
	if inv.Bools["--remove"] {
		return s.remove(phone)
	}
	return s.setUp(phone)
}

// phone is the iPhone to set up, or the exit code when there is none (yet).
func (s setup) phone(udid string) (simhelper.Phone, int) {
	var phones []simhelper.Phone
	if err := s.work(func(ctx context.Context) (err error) { phones, err = s.helper.Phones(ctx); return }); err != nil {
		return simhelper.Phone{}, s.failed(err)
	}
	if udid = strings.TrimSpace(udid); udid != "" {
		for _, p := range phones {
			if strings.EqualFold(p.UDID, udid) {
				return p, -1
			}
		}
		return simhelper.Phone{}, s.then("That iPhone is not connected to this Mac. Connect it with its cable and unlock it.")
	}
	if len(phones) == 1 {
		return phones[0], -1
	}
	if s.yes {
		return simhelper.Phone{}, s.then("More than one iPhone is connected. Leave only the one to set up, or name it with --udid.")
	}
	n, code := s.which("More than one iPhone is connected:", "Type the number of the one to set up: ", namesOf(phones))
	if code >= 0 {
		return simhelper.Phone{}, code
	}
	return phones[n], -1
}

// namesOf is each iPhone as its owner calls it, with more only where that does not tell them apart. An iPhone's id is never shown whole.
func namesOf(phones []simhelper.Phone) []string {
	times := map[string]int{}
	for _, p := range phones {
		times[p.Name]++
	}
	var names []string
	for _, p := range phones {
		name := p.Name
		if name == "" || times[name] > 1 {
			end := "its id ends in " + p.UDID[max(0, len(p.UDID)-4):]
			if p.IOS != "" {
				end = "iOS " + p.IOS + ", " + end
			}
			if name == "" {
				name = "an iPhone"
			}
			name += " (" + end + ")"
		}
		names = append(names, name)
	}
	return names
}

func (s setup) setUp(p simhelper.Phone) int {
	if err := p.Usable(); err != nil {
		return s.failed(err)
	}
	var teams []ios.Team
	if err := s.work(func(ctx context.Context) (err error) { teams, err = s.helper.Teams(ctx); return }); err != nil {
		return s.failed(err)
	}
	team, remembered := s.helper.Chosen(p, teams)
	if remembered && s.work(func(ctx context.Context) error { return s.helper.PhoneReady(ctx, p) }) == nil {
		release, code := s.hold(p)
		if code >= 0 {
			return code
		}
		defer release()
		fmt.Fprintf(s.out, "The helper app is on %s already.\n", p.Called())
		return s.try(p, team)
	}
	if !remembered {
		n := 0
		if len(teams) > 1 {
			if s.yes {
				fmt.Fprintln(s.errOut, "Xcode has more than one Apple team. Run this once without --yes to choose one; it is remembered.")
				return 1
			}
			var names []string
			for _, t := range teams {
				names = append(names, teamCalled(t))
			}
			var code int
			if n, code = s.which("Xcode has more than one Apple team:", "Type the number of the one to sign with: ", names); code >= 0 {
				return code
			}
		}
		team = teams[n]
	}

	// THE PLAN, and one question about all of it.
	fmt.Fprintf(s.out, "This puts a small helper app on %s, so that your AI tool can see and touch its screen.\n", p.Called())
	fmt.Fprintf(s.out, "It is built here with your Xcode and signed by your Apple team, %s. Apple adds this iPhone to that team.\n", teamCalled(team))
	fmt.Fprintln(s.out, "Only this Mac can reach it, over the cable. It stays on the iPhone and runs only while it is used.")
	fmt.Fprintf(s.out, "To take it off again: %s\n\n", command.Line("setup-ios --remove"))
	var older string
	if err := s.work(func(ctx context.Context) error { older = s.helper.OlderXcode(ctx, p); return nil }); err != nil {
		return s.failed(err)
	}
	if older != "" {
		fmt.Fprintf(s.out, "Your Xcode is made for iOS %s, and %s has iOS %s, so the app may not start there.\nIf you can, update Xcode in the App Store first.\n\n", older, p.Called(), p.IOS)
	}
	if !s.yes {
		fmt.Fprint(s.out, "Type yes to go on: ")
		if !strings.EqualFold(s.answer(), "yes") {
			return s.nothing()
		}
	}
	release, code := s.hold(p)
	if code >= 0 {
		return code
	}
	defer release()
	fmt.Fprintln(s.out)
	if err := s.work(func(ctx context.Context) error {
		if !s.helper.BuiltForPhone(ctx, p, team) {
			fmt.Fprintln(s.out, "Building the helper app. The first time takes about a minute.")
			fmt.Fprintln(s.out, askedForThePassword)
		}
		return s.helper.BuildForPhone(ctx, p, team)
	}); err != nil {
		var failed *simhelper.BuildFailed
		if !errors.As(err, &failed) {
			return s.failed(err)
		}
		fmt.Fprintf(s.errOut, "\nYour Xcode could not build the helper app. It said:\n  %s\n", failed.Reason)
		if team.Guessed { // Xcode did not say that it has this team, and then this is the likeliest reason
			return s.then(simhelper.NoAccount().Error())
		}
		return s.then("Open Xcode once and accept anything it asks.")
	}
	return s.try(p, team)
}

// askedForThePassword is said before macOS may open its window, which names a "login" keychain and not whose password it wants. It opens once for each
// thing that is signed, and looks the same after a right password as after a wrong one.
const askedForThePassword = `If macOS asks for the "login" keychain password, type the one you log in to this Mac with and press Always Allow.
It may ask several times. That does not mean the password was wrong.`

// teamCalled is a team as a person tells it from their others. Xcode ends a free team's name with a word for it in brackets, in the language it
// writes in, and marks the team as free besides. THE MARK IS WHAT IS SAID, in this program's own word, and it takes the place of those brackets.
func teamCalled(t ios.Team) string {
	if !t.Free {
		return t.Name
	}
	name := t.Name
	for _, pair := range [][2]string{{"(", ")"}, {"（", "）"}} {
		if at := strings.LastIndex(name, pair[0]); at > 0 && strings.HasSuffix(name, pair[1]) {
			name = strings.TrimSpace(name[:at])
			break
		}
	}
	return name + " (free)"
}

// try starts the helper for real, once: what "Done" rests on. THE LAST WORD OF EVERY RUN THAT ENDS WELL IS HERE, the short second one's too, so a
// person with a free account always hears that it ends.
func (s setup) try(p simhelper.Phone, team ios.Team) int {
	fmt.Fprintf(s.out, "Starting it once on %s, to check.\n", p.Called())
	err := s.work(func(ctx context.Context) error { return s.helper.TryOnPhone(ctx, p) })
	fmt.Fprintln(s.out)
	if err != nil {
		return s.failed(err)
	}
	fmt.Fprintln(s.out, "Done. Now ask your AI tool: What is on my iPhone's screen?")
	if team.Free {
		fmt.Fprintln(s.out, "With a free Apple account this lasts 7 days after it was built. Then run this again.")
	}
	return exitOK
}

func (s setup) remove(p simhelper.Phone) int {
	release, code := s.hold(p)
	if code >= 0 {
		return code
	}
	defer release()
	var found bool
	if err := s.work(func(ctx context.Context) (err error) { found, err = s.helper.TakeOffPhone(ctx, p); return }); err != nil {
		return s.failed(err)
	}
	if !found {
		fmt.Fprintf(s.out, "The helper app is not on %s. Nothing was done.\n", p.Called())
		return exitOK
	}
	fmt.Fprintf(s.out, "The helper app is off %s.\n", p.Called())
	fmt.Fprintln(s.out, "At Apple, this iPhone stays in your team's list of devices, and for some teams the helper app's name stays too. Neither does anything by itself.")
	return exitOK
}

// hold claims the iPhone on this whole Mac, as connect and an AI tool's session do.
func (s setup) hold(p simhelper.Phone) (release func(), code int) {
	release, err := setupHolds(p.UDID)
	if errors.Is(err, state.ErrPhoneHeld) {
		return nil, s.then("Another program is using " + p.Called() + ": connect, or an AI tool. Close it.")
	}
	if err != nil {
		return nil, s.failed(err)
	}
	return release, -1
}

// work does one thing that Ctrl-C ends properly: what Apple's tools were doing is ended with it. While a question waits there is nothing to
// end, and Ctrl-C ends the program as it always does.
func (s setup) work(do func(ctx context.Context) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := do(ctx)
	if ctx.Err() != nil {
		return errStopped
	}
	return err
}

var errStopped = errors.New("stopped")

// failed says what stands in the way, and what to do about it.
func (s setup) failed(err error) int {
	var step *simhelper.Step
	switch {
	case errors.Is(err, errStopped):
		fmt.Fprintln(s.errOut, "Stopped.")
	case errors.Is(err, simhelper.NeedsAMac()):
		fmt.Fprintln(s.errOut, err)
	case errors.As(err, &step):
		if step.Reason != "" {
			fmt.Fprintf(s.errOut, "What was seen: %s\n", simhelper.WithoutIDs(step.Reason))
		}
		return s.then(step.Says)
	default:
		fmt.Fprintf(s.errOut, "This did not work: %s\n", simhelper.WithoutIDs(err.Error()))
		return s.then("Pull the cable out and connect it again.")
	}
	return 1
}

// then is one step a person does, and the same command after it.
func (s setup) then(says string) int {
	fmt.Fprintln(s.errOut, says+" Then run this again.")
	return 1
}

func (s setup) nothing() int {
	fmt.Fprintln(s.out, "\nNothing was done.")
	return exitMistake
}

// which asks for one of several by its number. Anything else is an answer too: none.
func (s setup) which(says, asks string, names []string) (int, int) {
	fmt.Fprintln(s.out, says)
	for i, name := range names {
		fmt.Fprintf(s.out, "  %d. %s\n", i+1, name)
	}
	fmt.Fprint(s.out, asks)
	n, err := strconv.Atoi(s.answer())
	if err != nil || n < 1 || n > len(names) {
		return 0, s.nothing()
	}
	fmt.Fprintln(s.out)
	return n - 1, -1
}

// answer is one line a person typed; "" when nobody did.
func (s setup) answer() string {
	line, _ := s.in.ReadString('\n')
	return strings.TrimSpace(line)
}
