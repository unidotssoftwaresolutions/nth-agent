package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/connect"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// ── WHICH PHONES THIS COMPUTER IS FOR, ASKED ONCE (AN_AGENT_ANYONE_CAN_SET_UP) ───────────────────────────────────────
//
// What decides it, in order: --platforms, typed now and kept; --skip, for this run; the answer kept in the state folder;
// the farm's word, when the farm knows which phones this workspace tests; on Linux and Windows the system itself, which
// serves Android phones only; and, at a terminal, the question. With none of them — a service, CI — it stays undecided, and
// what is attached says what is needed.
//
// A QUESTION THE FARM CAN ANSWER IS NOT ASKED (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS). connect registers first, and
// the farm's answer to that is where its word is; only when it holds none is the person asked, then and there (farmsWord).

// thisSystem is runtime.GOOS, and choiceIn the folder the answer is kept under. TEST SEAMS.
var (
	thisSystem = runtime.GOOS
	choiceIn   = state.ConfigDir
)

// askPlatformsFor is how long connect waits for the answer: it may have been started where nobody is looking, and a phone
// that is not offered because of a question is worse than no answer. doctor is run by somebody reading it, and waits.
var askPlatformsFor = time.Minute

// choosing is one command's way to ask.
type choosing struct {
	in     io.Reader
	out    io.Writer
	errOut io.Writer
	mayAsk bool
	aiTool bool            // "none, only my AI tool" is an answer too: doctor's, which says what that needs
	within time.Duration   // 0 = as long as it takes
	stop   <-chan struct{} // closed when the run is stopped, which ends the question without a word; nil = never
}

// choosePlatforms is which phones this computer is for, and the exit code when the command line cannot be used (-1: go on).
func choosePlatforms(inv *invocation, c choosing) (platforms.Decision, int) {
	noColor := inv.Bools["--no-color"]
	skip, err := connect.ParseSkip(inv.Values["--skip"])
	if err != nil {
		refuse(c.errOut, noColor, skipMistake(err))
		return platforms.Decision{}, exitMistake
	}
	mac := thisSystem == "darwin"
	decision := platforms.Decision{}
	if typed := inv.first(platforms.Flag); typed != "" {
		decision, err = platforms.Parse(typed)
		if err != nil {
			refuse(c.errOut, noColor, ui.Problem{What: platforms.Flag + ": " + err.Error(), Why: nothingRan,
				Do: "say which phones this computer runs tests on, as in: " + command.Line(inv.Verb+" "+platforms.Flag+" android")})
			return platforms.Decision{}, exitMistake
		}
		if decision.IOS && !mac {
			refuse(c.errOut, noColor, ui.Problem{What: platforms.Flag + " " + typed + ": iPhones need a Mac, and this computer is not one",
				Why: nothingRan, Do: command.Line(inv.Verb + " " + platforms.Flag + " android")})
			return platforms.Decision{}, exitMistake
		}
		keepPlatforms(decision, c.errOut, noColor)
	} else {
		decision = keptPlatforms(mac)
	}
	if len(skip) > 0 {
		kept := decision.Decided()
		return platforms.Decision{By: platforms.Skipped,
			Android: !skip[inventory.Android] && (!kept || decision.Android),
			IOS:     mac && !skip[inventory.IOS] && (!kept || decision.IOS)}, -1
	}
	if !decision.Decided() {
		decision = keptWord().Decision()
	}
	if decision.Decided() {
		return decision, -1
	}
	return askedOrSystem(c, noColor), -1
}

// askedOrSystem is the end of the order: nobody chose and the farm did not say. Undecided when nobody is there to ask.
func askedOrSystem(c choosing, noColor bool) platforms.Decision {
	if !c.mayAsk || !ui.AtTerminal(c.in, c.out) {
		return platforms.Decision{}
	}
	if thisSystem != "darwin" {
		return platforms.Decision{By: platforms.System, Android: true}
	}
	answer, ok := askPlatforms(c)
	if !ok || !answer.Decided() {
		return platforms.Decision{}
	}
	keepPlatforms(answer, c.errOut, noColor)
	return answer
}

// ── WHAT THE FARM SAYS THIS WORKSPACE TESTS (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS) ───────────────────────────

// keptWord is the farm's latest word as connect kept it, or none: doctor and devices read it without connecting.
func keptWord() platforms.Heard {
	configDir, err := choiceIn()
	if err != nil {
		return platforms.Heard{}
	}
	return state.LoadWorkspace(configDir, time.Now())
}

// writeWordAgain is how old the kept word's time may grow while the farm keeps saying the same: it is said on every
// heartbeat, and a file written every ten seconds would say no more than one written every hour.
const writeWordAgain = time.Hour

// farmsWord is what connect does with each answer of the farm: it keeps the word for doctor and devices, and says which
// phones this computer is for now. It runs on connect's one loop.
type farmsWord struct {
	decided platforms.Decision // before the farm was heard (choosePlatforms)
	skip    map[inventory.Platform]bool
	ask     func() platforms.Decision // when nobody chose and the farm did not say; asked once
	asked   bool
	kept    platforms.Heard
	wrote   bool // this run wrote or removed the file, so kept is what is in it
}

// hears is one answer: said is the farm's word, empty when it gave none, and registering when it is a registration's.
func (f *farmsWord) hears(said []inventory.Platform, registering bool) platforms.Decision {
	f.keep(said, time.Now())
	if by := f.decided.By; by == platforms.Skipped || by == platforms.Told {
		return f.decided // a person's word is never overridden
	}
	if word := (platforms.Heard{Platforms: said}).Decision(); word.Decided() {
		return word
	}
	if f.decided.By == platforms.Farm {
		f.decided = platforms.Decision{} // the word kept from an earlier run, which the farm no longer gives
	}
	if !registering || f.asked || f.ask == nil {
		return f.decided
	}
	f.asked = true
	f.decided = f.ask()
	for p := range f.decided.Skips() {
		f.skip[p] = true // the probes read this set every time (connect.ProbeSet)
	}
	return f.decided
}

// keep writes the word when it changed or its time is old. Not being able to stops nothing and is not said: doctor then
// asks the person, as it did before it could read one, and the next answer tries again.
func (f *farmsWord) keep(said []inventory.Platform, now time.Time) {
	if f.wrote && slices.Equal(said, f.kept.Platforms) && (len(said) == 0 || now.Sub(f.kept.At) < writeWordAgain) {
		return
	}
	configDir, err := choiceIn()
	if err == nil {
		err = state.KeepWorkspace(configDir, said, now)
	}
	if err == nil {
		f.kept, f.wrote = platforms.Heard{Platforms: said, At: now}, true
	}
}

// settledPlatforms is which phones this computer is for as far as anybody said, a person first and then the farm: choosePlatforms' order for a command
// that takes no choice and asks no question.
func settledPlatforms(mac bool) platforms.Decision {
	if kept := keptPlatforms(mac); kept.Decided() {
		return kept
	}
	return keptWord().Decision()
}

// keptPlatforms is the answer in the state folder, as far as this system can serve it; undecided when there is none.
func keptPlatforms(mac bool) platforms.Decision {
	configDir, err := choiceIn()
	if err != nil {
		return platforms.Decision{}
	}
	kept, err := platforms.Parse(state.LoadPlatforms(configDir))
	if err != nil {
		return platforms.Decision{}
	}
	if kept.IOS = kept.IOS && mac; kept.Word() == "" {
		return platforms.Decision{}
	}
	return kept
}

// keepPlatforms writes the choice. Not being able to is said, and stops nothing: this run uses it all the same.
func keepPlatforms(d platforms.Decision, errOut io.Writer, noColor bool) {
	configDir, err := choiceIn()
	if err == nil {
		err = state.SavePlatforms(configDir, d.Word())
	}
	if err != nil {
		refuse(errOut, noColor, ui.Problem{Level: ui.LevelLook, What: "your choice could not be kept: " + err.Error(),
			Why: "This run uses it, and the next one will ask again.", Do: "make sure this account can write the agent's folder: " + stateFolder()})
	}
}

// askPlatforms is the question, and whether it was answered. A wrong answer is asked again, twice; then the run goes on
// without one, because doctor and connect both have something true to say undecided.
func askPlatforms(c choosing) (platforms.Decision, bool) {
	asks, again := "Type 1, 2 or 3: ", "1 is Android, 2 is iPhone, 3 is both: "
	if c.aiTool {
		asks = "  4  none, I only want my AI tool to use my phone\nType 1, 2, 3 or 4: "
		again = "1 is Android, 2 is iPhone, 3 is both, 4 is none: "
	}
	fmt.Fprint(c.out, "Which phones will this computer run tests on?\n  1  Android\n  2  iPhone\n  3  both\n"+asks)
	type read struct {
		decision platforms.Decision
		ok       bool
	}
	answered := make(chan read, 1)
	go func() {
		for tries := 0; ; tries++ {
			line, err := ui.ReadLine(c.in)
			if err != nil {
				answered <- read{}
				return
			}
			if c.aiTool && strings.TrimSpace(line) == "4" {
				answered <- read{ok: true} // undecided, and nothing is kept: no run was asked for
				return
			}
			d, err := platforms.Parse(line)
			if err == nil {
				answered <- read{d, true}
				return
			}
			if tries == 2 {
				answered <- read{}
				return
			}
			fmt.Fprint(c.out, again)
		}
	}()
	var timeout <-chan time.Time
	if c.within > 0 {
		timeout = time.After(c.within)
	}
	select {
	case a := <-answered:
		if a.ok {
			fmt.Fprintln(c.out)
			return a.decision, true
		}
	case <-timeout:
	case <-c.stop:
		fmt.Fprintln(c.out)
		return platforms.Decision{}, false
	}
	fmt.Fprint(c.out, "\nNo answer, so nothing was kept: the phones attached now decide.\n\n")
	return platforms.Decision{}, false
}

// ── A SECRET IS ASKED FOR, NEVER TYPED INTO A LINE (AN_AGENT_ANYONE_CAN_SET_UP) ──────────────────────────────────────

// askSecret is a secret typed at this terminal and not shown, or "" when nobody is there to ask or nothing was typed.
// about says where it is found and what becomes of it.
func askSecret(in io.Reader, out io.Writer, about, label string) string {
	typed, isFile := in.(*os.File)
	if !isFile || !ui.AtTerminal(in, out) {
		return ""
	}
	fmt.Fprintln(out, about)
	for tries := 0; tries < 3; tries++ {
		value, err := ui.AskSecret(typed, out, label+" (not shown as you type): ")
		if err != nil && !errors.Is(err, ui.ErrNoAnswer) {
			return "" // the echo could not be turned off, so nothing was asked
		}
		if value != "" || err != nil {
			return value
		}
	}
	return ""
}

// askToken and askBrowserStackKey are the two secrets connect and upload ask for.
func askToken(in io.Reader, out io.Writer) string {
	return askSecret(in, out, "connect needs your workspace's agent token: in NthCase, Settings → Agent tokens. It is used for this run and not saved.", "Agent token")
}

func askBrowserStackKey(in io.Reader, out io.Writer) string {
	return askSecret(in, out, "Your BrowserStack access key is on your BrowserStack account page. It stays on this computer and is not saved.", "BrowserStack access key")
}
