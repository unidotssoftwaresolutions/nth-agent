package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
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
// on Linux and Windows the system itself, which serves Android phones only; and, at a terminal, the question. With none of
// them — a service, CI — it stays undecided, and what is attached says what is needed.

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
	within time.Duration // 0 = as long as it takes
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
	if decision.Decided() || !c.mayAsk || !ui.AtTerminal(c.in, c.out) {
		return decision, -1
	}
	if !mac {
		return platforms.Decision{By: platforms.System, Android: true}, -1
	}
	answer, ok := askPlatforms(c)
	if !ok {
		return platforms.Decision{}, -1
	}
	keepPlatforms(answer, c.errOut, noColor)
	return answer, -1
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
	fmt.Fprint(c.out, "Which phones will this computer run tests on?\n  1  Android\n  2  iPhone\n  3  both\nType 1, 2 or 3: ")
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
			d, err := platforms.Parse(line)
			if err == nil {
				answered <- read{d, true}
				return
			}
			if tries == 2 {
				answered <- read{}
				return
			}
			fmt.Fprint(c.out, "1 is Android, 2 is iPhone, 3 is both: ")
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
