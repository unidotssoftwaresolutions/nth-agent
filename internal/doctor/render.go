package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/capture"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// Options is what the CALLER decided about this rendering. A struct rather than positional bools so a new
// decision cannot be silently defaulted at a call site that never heard of it — Go has no default arguments, so
// every caller states both answers.
type Options struct {
	// Mode is how the output is dressed — colour, marks and width — decided by ui.For at the call site, the only place
	// that knows both the real stdout and what the person typed. The zero value is plain, folded at ui.ReportWidth.
	Mode ui.Mode
	// Why prints EVERY check with its caveats and its reason (everyCheck). Default off: the short screen says which
	// platforms are ready and what to do (short.go), and its last lines name this flag.
	Why bool
	// StateFolder is where this account's agent keeps its node identity and its other files on this machine
	// (state.Folder), said after the checks; "" says nothing (WHAT_THE_FIRST_TRY_SHOWED).
	StateFolder string
}

// wrapWidth is the width a report folds to off a terminal (ui.ReportWidth): a fixed width a person can paste and anyone
// else render the same. On a terminal, ui.Mode.Report folds to the terminal, up to ui.Measure.
const wrapWidth = ui.ReportWidth

// Human prints the answer for a person: the short screen (short.go), or with Why every check there is (everyCheck).
func Human(w io.Writer, r Report, opts Options) error {
	if opts.Why {
		return everyCheck(w, r, opts)
	}
	return short(w, r, opts)
}

// everyCheck is doctor --why: what stops runs, then every other check, each with what it did not establish and why it is
// required, then network capture and the agent's state folder.
//
// THE MOST IMPORTANT THING FIRST (AN_AGENT_THAT_SPEAKS_PLAINLY). The question a reader opens this to answer is "is
// anything wrong, and what", so the answer is the first line: in red, how many things stop runs here, and each of them in
// the three parts every problem the agent says is said in — what is wrong, why it matters, what to do. Or, in green, that
// nothing here stops a run. The other checks follow, a line each, by urgency: what could not be established and what
// needs a look (yellow, each with what to do), what is ready (green), what this machine does not need (dim).
func everyCheck(w io.Writer, r Report, opts Options) error {
	r = fitForTerminal(r)
	m, width := opts.Mode, opts.Mode.Report()
	var b strings.Builder
	say := func(lines ...string) {
		for _, line := range lines {
			b.WriteString(line + "\n")
		}
	}
	pad := strings.Repeat(" ", m.GutterWidth())

	blocking := r.Blocking()
	unknown := 0
	for _, c := range r.Checks {
		// An advisory check stops no run, read or not, so it is not what the headline counts (appium_log.go).
		if c.State == Unknown && !c.Advisory {
			unknown++
		}
	}
	// SINGULAR AND PLURAL, WRITTEN OUT: "1 thing stops", "2 things stop" — never "thing(s)".
	if r.RunsUnasked {
		writeAITools(say, m, r.AITools, true, width)
		writeSimulators(say, m, r.AIToolsOnIOS, width)
		writeIPhones(say, m, r.AIToolsOnIPhone, width)
		say("")
	}
	switch {
	case r.RunsUnasked && len(blocking) == 0: // "nothing stops a run" is no answer to somebody whose AI tool cannot use a phone yet
		say(m.Headline(ui.LevelLook, "What NthCase test runs would need. Skip it if you only want your AI tool to use the phone"))
	case r.RunsUnasked && len(blocking) > 0:
		say(m.Headline(ui.LevelLook, things(len(blocking), "thing")+" to do for NthCase test runs, which need Appium. Your AI tool does not"))
	case len(blocking) == 1:
		say(m.Headline(ui.LevelStop, "1 thing stops runs on this machine"))
	case len(blocking) > 1:
		say(m.Headline(ui.LevelStop, fmt.Sprintf("%d things stop runs on this machine", len(blocking))))
	case unknown > 0:
		// NOT "everything is fine" — some checks are unknown, and saying otherwise would be the confident lie this whole
		// package exists to avoid. So not green either.
		checks := "1 check"
		if unknown > 1 {
			checks = fmt.Sprintf("%d checks", unknown)
		}
		say(m.Headline(ui.LevelLook, "Nothing here stops a run — "+checks+" could not be established"))
		say(ui.Fold(`Anything marked "could not establish" below is unknown, not clear.`, "", "", width)...)
	default:
		say(m.Headline(ui.LevelGood, "Ready: nothing here stops a run"))
	}
	for _, c := range blocking {
		say(m.Problem(ui.Problem{Level: ui.LevelStop, What: checkLine(c), Why: WhatItStops(c), Do: c.Remedy}, width, false)...)
		writeReference(say, m, pad, c, opts, width)
	}

	rest := inUrgencyOrder(r.Checks)[len(blocking):]
	if len(rest) > 0 {
		say("")
		if len(blocking) > 0 {
			say(m.Dim("The other checks"))
		}
	}
	for _, c := range rest {
		switch urgencyGroup(c) {
		case 1, 2:
			say(m.Problem(ui.Problem{Level: ui.LevelLook, What: checkLine(c), Why: WhatItStops(c), Do: c.Remedy}, width, false)...)
		case 4:
			say(m.Marked(ui.MarkNote, checkLine(c), m.Dim, width)...)
			if c.Remedy != "" {
				say(m.DoLine(pad, c.Remedy, width)...)
			}
		default:
			say(m.Marked(ui.MarkOK, checkLine(c), nil, width)...)
			if c.Remedy != "" {
				say(m.DoLine(pad, c.Remedy, width)...)
			}
		}
		writeReference(say, m, pad, c, opts, width)
	}

	if r.installs.says != "" {
		say("")
		say(m.Marked(ui.MarkLook, "Installing an app: "+r.installs.says, m.Look, width)...)
		say(m.DoLine(pad, r.installs.do, width)...)
	}
	if r.AITools != nil && !r.RunsUnasked {
		say("")
		writeAITools(say, m, r.AITools, false, width)
		writeSimulators(say, m, r.AIToolsOnIOS, width)
		writeIPhones(say, m, r.AIToolsOnIPhone, width)
	}
	writeCapture(say, r.Capture, width)
	if r.Workspace.Decision().Decided() {
		say("")
		say(m.Marked(ui.MarkNote, workspaceLine(r), m.Dim, width)...)
	}
	if opts.StateFolder != "" {
		say("")
		say(m.Marked(ui.MarkNote, "agent state folder: "+farm.OneLineForTerminal(opts.StateFolder)+" — this machine's node identity (node-id) "+
			"and the agent's other files for this account", m.Dim, width)...)
	}
	if len(blocking) > 0 {
		say("")
		say(m.Dim("We do not install anything on your machine. This command reports; you decide."))
	}
	return write(w, b.String())
}

// workspaceLine is what the farm said this workspace tests, when, and what decided here: doctor --why's to say in full.
func workspaceLine(r Report) string {
	said := "your workspace tests " + r.Workspace.Decision().Phones() + " (the farm said so on " + r.Workspace.At.UTC().Format("2 January 2006, 15:04 UTC") + ")"
	switch r.DecidedBy {
	case platforms.Farm:
		return said + ": that is what this computer is set for, because nobody chose here — " + platforms.Flag + " changes it"
	case platforms.Told:
		return said + "; what this computer is set for is your own choice, and it stands — " + platforms.Flag + " changes it"
	case platforms.Skipped:
		return said + "; " + "--skip decides this run"
	}
	return said
}

// checkLine is a check's one line: its name, the word for its state, and what was observed.
func checkLine(c Check) string { return c.Name + ": " + headline(c) + detailSuffix(c) }

// writeReference is what a check did not establish, and why it is a requirement at all — dim, under the check.
//
// WHAT THIS DID NOT ESTABLISH. On a FAILING check this is diagnosis and prints by default. On any other it is reference —
// and it moves behind --why, with the count line, because these paragraphs are the opposite of noise: three of the six
// named limits have since turned out to be the actual cause. NOTHING IS DELETED and nothing is ever silently withheld.
//
// WHY THIS IS A REQUIREMENT AT ALL is REFERENCE on every check, failing ones included: the remedy is the action and the
// caveat is the diagnosis, so this prints only behind the flag. Last on purpose.
func writeReference(say func(...string), m ui.Mode, pad string, c Check, opts Options, width int) {
	if c.Limits != "" && (opts.Why || c.Blocks()) {
		say(m.Indented(pad, "not established: "+c.Limits, m.Dim, width)...)
	}
	if c.Need != "" && opts.Why {
		say(m.Indented(pad, "why required: "+c.Need, m.Dim, width)...)
	}
}

// writeCapture states network capture on this machine after the checks, each line folded at the report's width and kept
// at its own indent.
func writeCapture(say func(...string), status *capture.Status, width int) {
	if status == nil || len(status.Lines) == 0 {
		return
	}
	say("")
	for _, line := range status.Lines {
		for _, piece := range strings.Split(line, "\n") {
			text := strings.TrimLeft(piece, " ")
			indent := strings.Repeat(" ", len(piece)-len(text))
			say(ui.Fold(text, indent, indent, width)...)
		}
	}
}

// WhyFlag is the flag that prints every caveat — named here so the count line, the usage text and the seals all
// spell it the same way.
//
// WHY "--why": at the moment a reader distrusts this output they are asking "why did it say ready?", and that is
// the question these paragraphs answer — each one states what a green answer did NOT establish. It is also the
// shortest thing to type at exactly that moment. The count line always spells it out, so the name never has to
// be guessed at.
const WhyFlag = "--why"

// inUrgencyOrder groups the checks by what a reader needs first, PRESERVING the declared order inside each group
// — the checks are emitted in dependency order (adb before adb server before Appium), and losing that inside a
// group would turn a sequence into a list.
//
// The groups, and why in this order: what STOPS a run; what could not be ESTABLISHED (not a failure, but the one
// thing a reader cannot act on without knowing); what is true and does NOT stop a run; what is fine; what this
// machine does not need.
func inUrgencyOrder(checks []Check) []Check {
	groups := make([][]Check, 5)
	for _, c := range checks {
		groups[urgencyGroup(c)] = append(groups[urgencyGroup(c)], c)
	}
	out := make([]Check, 0, len(checks))
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func urgencyGroup(c Check) int {
	switch {
	case c.Blocks():
		return 0
	case c.State == Unknown:
		return 1
	case c.Advisory:
		return 2
	case c.State == NotRequired:
		return 4
	default:
		return 3
	}
}

func headline(c Check) string {
	switch c.State {
	case Satisfied:
		return "ready"
	case Missing:
		if c.OnlyIf != "" {
			return "missing"
		}
		// ADVISORY IS SAID IN WORDS, NOT ONLY IN COLOUR AND NOT ONLY IN THE GUTTER (seal 5). Lower case on
		// purpose: capitals are how this output shouts, and a check that stops nothing has nothing to shout
		// about. The previous slice made the STATE say what is true and Advisory say what it costs; a renderer
		// that printed both as "MISSING" would undo that decision at the presentation layer.
		if c.Advisory {
			return "missing (does not stop a run)"
		}
		return "MISSING"
	case NotRunning:
		// AMENDED (AN_AGENT_ANYONE_CAN_SET_UP). WAS: "INSTALLED, NOT RUNNING", said of an Appium endpoint whether or not an
		// Appium is installed, which is the Appium check's to say.
		return "NOT RUNNING"
	case Unreachable:
		return "NOT REACHABLE FROM HERE"
	case NotRequired:
		return "not needed on this machine"
	default:
		return "could not establish"
	}
}

func detailSuffix(c Check) string {
	said := ""
	if c.Detail != "" {
		said = " — " + c.Detail
	}
	if c.OnlyIf != "" {
		said += " (" + c.OnlyIf + ")"
	}
	return said
}

func write(w io.Writer, text string) error {
	_, err := io.WriteString(w, text)
	return err
}

// JSON is the same facts, machine-readable — the shape `devices --json` already established.
func JSON(w io.Writer, r Report) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(r)
}

// ExitCode follows the README's existing contract, read onto this command's subject:
//
//	0 — this command established the truth about the machine and nothing is blocking a run.
//	1 — something IS blocking a run here. A person has to act; the remedies say what.
//
// AN UNKNOWN IS NOT A FAILURE. A check that could not establish its answer leaves the code at 0 with the
// uncertainty stated in the output, exactly as `devices` treats an answered-with-caveat: reporting "I could not
// tell" as a failure would train a reader to ignore the code.
func ExitCode(r Report) int {
	if len(r.Blocking()) > 0 {
		return 1
	}
	// A platform somebody CHOSE that is not ready is a person's to act on as well, though no check found a fault: an
	// iPhone whose WebDriverAgent nobody declared (AN_AGENT_ANYONE_CAN_SET_UP).
	if r.DecidedBy != "" && r.DecidedBy != platforms.Undecided {
		for _, line := range r.Platforms {
			if line.Readiness == NotReady {
				return 1
			}
		}
	}
	return 0
}

// fitForTerminal is r with every observed value made fit for a terminal (WHAT_A_LEASE_CAN_ASK): a check's detail holds a
// phone's id and its tool's own word for its state, and the capture lines a phone's model as the phone gave it, and an
// escape code in any of them would drive the reader's terminal. Each keeps its own line breaks; --json is left as it is,
// escaped by its encoder.
func fitForTerminal(r Report) Report {
	lines := make([]PlatformLine, len(r.Platforms))
	for i, line := range r.Platforms {
		line.Says = farm.OneLineForTerminal(line.Says)
		lines[i] = line
	}
	r.Platforms = lines
	steps := make([]Step, len(r.Steps))
	for i, step := range r.Steps {
		step.Title, step.Why, step.Note = farm.OneLineForTerminal(step.Title), farm.ForTerminal(step.Why), farm.ForTerminal(step.Note)
		commands := make([]string, len(step.Commands))
		for j, typed := range step.Commands {
			commands[j] = farm.OneLineForTerminal(typed)
		}
		step.Commands = commands
		ways := make([]Way, len(step.Ways))
		for j, way := range step.Ways {
			ways[j] = Way{Says: farm.ForTerminal(way.Says), Command: farm.OneLineForTerminal(way.Command)}
		}
		step.Ways = ways
		steps[i] = step
	}
	r.Steps = steps
	r.Next = farm.OneLineForTerminal(r.Next)
	checks := make([]Check, len(r.Checks))
	for i, c := range r.Checks {
		c.Name, c.Detail, c.Remedy = farm.ForTerminal(c.Name), farm.ForTerminal(c.Detail), farm.ForTerminal(c.Remedy)
		c.Limits, c.Need = farm.ForTerminal(c.Limits), farm.ForTerminal(c.Need)
		checks[i] = c
	}
	r.Checks = checks
	for _, line := range []**AITools{&r.AITools, &r.AIToolsOnIOS, &r.AIToolsOnIPhone} {
		if *line == nil {
			continue
		}
		tools := **line
		tools.Says, tools.Then = farm.OneLineForTerminal(tools.Says), farm.ForTerminal(tools.Then)
		*line = &tools
	}
	if r.Capture != nil {
		status := *r.Capture
		status.Lines = make([]string, len(r.Capture.Lines))
		for i, line := range r.Capture.Lines {
			status.Lines[i] = farm.ForTerminal(line)
		}
		r.Capture = &status
	}
	return r
}
