package doctor

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// ── THE SCREEN A NEW CUSTOMER READS (AN_AGENT_ANYONE_CAN_SET_UP) ─────────────────────────────────────────────────────
//
// One question, "can this computer run MY tests, and if not, what do I do": a line for each platform, the steps in order
// with the commands to copy, and the one command that comes next. Every check, with what it did not establish and why it
// is required, is doctor --why, and the line that says how many checks there are names it.
//
// NOTHING UNKNOWN IS SHOWN AS FINE. A check that could not be read and that a person can do something about is said here; one
// that asks nothing of them now (Check.Later) is counted.

// setFor is what this computer is set for, and how to change it.
func setFor(by platforms.By, r Report) (says, change string) {
	var ready []string
	elsewhere := false // a platform this system cannot serve is no choice to offer
	for _, line := range r.Platforms {
		elsewhere = elsewhere || line.Readiness == NotOnThis
		if line.Readiness != NotForThis && line.Readiness != NotOnThis {
			ready = append(ready, platforms.Phones(line.Platform))
		}
	}
	phones := strings.Join(ready, " and ")
	if phones == "" {
		phones = "no phones of its own"
	}
	switch by {
	case platforms.Farm:
		return farmSetFor(r)
	case platforms.Told:
		says := "This computer is set for " + phones + "."
		if elsewhere {
			return says + missed(r), ""
		}
		other := "android"
		if len(ready) == 1 {
			other = "both"
		}
		if wants := missed(r); wants != "" {
			return says + wants, command.Line("doctor " + platforms.Flag + " " + r.Workspace.Decision().Word())
		}
		return says, command.Line("doctor " + platforms.Flag + " " + other)
	case platforms.Skipped:
		return "This run is about " + phones + " (--skip).", ""
	case platforms.System:
		return "This computer can test " + phones + ".", ""
	}
	if elsewhere {
		return "Nobody has said whether this computer is for " + phones + ".", command.Line("doctor " + platforms.Flag + " android")
	}
	return "Nobody has said which phones this computer is for.", command.Line("doctor " + platforms.Flag + " android")
}

// farmSetFor is setFor when the farm's word decided it: these are the phones this workspace tests, and nobody here chose.
// Where this system can serve none of them, that is the first thing to know.
func farmSetFor(r Report) (says, change string) {
	var here, cannot []string
	other := "both"
	for _, line := range r.Platforms {
		switch {
		case line.Readiness == NotOnThis && r.Workspace.Decision().For(line.Platform):
			cannot, other = append(cannot, platforms.Phones(line.Platform)), "android"
		case line.Readiness == NotOnThis:
			other = ""
		case line.Readiness != NotForThis && line.Readiness != OnlyIfYouTest:
			here = append(here, platforms.Phones(line.Platform))
		}
	}
	if len(here) == 0 && len(cannot) > 0 {
		return "Your workspace tests " + strings.Join(cannot, " and ") + ", which this computer cannot test.",
			command.Line("doctor " + platforms.Flag + " " + other)
	}
	says = "This computer is set for " + strings.Join(here, " and ") + ", which your workspace tests."
	if len(here) == len(platforms.All) {
		other = "android"
	}
	if other == "" || len(cannot) > 0 {
		return says, ""
	}
	return says, command.Line("doctor " + platforms.Flag + " " + other)
}

// missed is said beside a person's choice only when it covers none of the phones the workspace tests: no test of that
// workspace can run here, which is worth one sentence. The choice stands. Any smaller difference is doctor --why's to say.
func missed(r Report) string {
	chosen := platforms.Decision{By: r.DecidedBy}
	for _, line := range r.Platforms {
		if line.Readiness != NotForThis && line.Readiness != NotOnThis {
			chosen.Android, chosen.IOS = chosen.Android || line.Platform == inventory.Android, chosen.IOS || line.Platform == inventory.IOS
		}
	}
	if !r.Workspace.Misses(chosen) {
		return ""
	}
	return " Your workspace tests " + r.Workspace.Decision().Phones() + "."
}

func short(w io.Writer, r Report, opts Options) error {
	r = fitForTerminal(r)
	m, width := opts.Mode, opts.Mode.Report()
	var b strings.Builder
	say := func(lines ...string) {
		for _, line := range lines {
			b.WriteString(line + "\n")
		}
	}
	pad := strings.Repeat(" ", m.GutterWidth())
	// A COMMAND IS NEVER FOLDED: one broken over two lines is copied in halves.
	commands := func(indent string, typed ...string) {
		for _, c := range typed {
			say(m.DoLine(indent, c, 0)...)
		}
	}

	forRuns := func() {
		say("", m.Bold("Only for NthCase test runs"))
		say(m.Indented("", "Skip this if you only want your AI tool to use the phone.", m.Dim, width)...)
	}
	if r.RunsUnasked { // what works here comes first, or the one step to it
		writeAITools(say, m, r.AITools, true, width)
		writeSimulators(say, m, r.AIToolsOnIOS, width)
		writeIPhones(say, m, r.AIToolsOnIPhone, width)
	}
	notYet := r.RunsUnasked && !r.AITools.Ready // nothing about runs is between that step and its reader
	if notYet {
		forRuns()
	}
	for _, line := range r.Platforms {
		text := platforms.Name(line.Platform) + ": " + line.Says
		if r.RunsUnasked {
			say(m.Marked(ui.MarkNote, text, m.Dim, width)...)
			continue
		}
		switch line.Readiness {
		case Ready:
			say(m.Marked(ui.MarkOK, text, m.Good, width)...)
		case NotReady:
			say(m.Marked(ui.MarkStop, text, m.Stop, width)...)
		case NotKnown:
			say(m.Marked(ui.MarkLook, text, m.Look, width)...)
		default:
			say(m.Marked(ui.MarkNote, text, m.Dim, width)...)
		}
	}

	if !r.RunsUnasked {
		writeAITools(say, m, r.AITools, false, width)
		writeSimulators(say, m, r.AIToolsOnIOS, width)
		writeIPhones(say, m, r.AIToolsOnIPhone, width)
	}

	if len(r.Platforms) > 0 && (!r.RunsUnasked || notYet) {
		says, change := setFor(r.DecidedBy, r)
		if change != "" {
			label := " To change it: "
			if strings.HasSuffix(says, "cannot test.") {
				label = " To set it for Android phones: "
			}
			if r.DecidedBy == platforms.Undecided {
				label = " To say so: "
				if strings.Contains(says, "which phones") {
					label = " To say so (or iphone, or both): "
				}
			}
			says += label + change
		}
		say(m.Indented("", says, m.Dim, width)...)
	}
	steps := withEveryStop(r)
	if r.RunsUnasked && !notYet {
		forRuns()
	}
	for i, step := range steps {
		say("")
		number := fmt.Sprintf("%d. ", i+1)
		indent := strings.Repeat(" ", len(number))
		title := ui.Fold(step.Title, indent, indent, width)
		for j, line := range title {
			if j == 0 {
				say(number + m.Bold(strings.TrimPrefix(line, indent)))
				continue
			}
			say(indent + m.Bold(strings.TrimPrefix(line, indent)))
		}
		if step.Why != "" {
			say(m.Indented(indent, step.Why, m.Dim, width)...)
		}
		commands(indent, step.Commands...)
		for _, way := range step.Ways {
			say(m.Indented(indent, way.Says, nil, width)...)
			if way.Command != "" {
				commands(indent, way.Command)
			}
		}
		if step.Note != "" {
			if len(step.Commands) == 0 {
				say(m.DoLine(indent, step.Note, width)...)
			} else {
				say(m.Indented(indent, step.Note, nil, width)...)
			}
		}
	}

	later, looks := 0, 0
	for _, c := range r.Checks {
		switch {
		case c.State == Unknown && (c.Later || c.OnlyIf != ""):
			later++
		case inAStep(steps, c.Name): // said above, with what to do
		case c.Blocks(), c.Later, c.OnlyIf != "", c.State == NotRequired, c.State == Satisfied && !c.Advisory:
		default:
			if looks == 0 {
				say("")
			}
			looks++
			say(m.Problem(look(c), width, false)...)
		}
	}

	if r.Capture != nil && (r.Capture.On || r.Capture.CAProblem != "" || len(r.Capture.Owed) > 0) {
		writeCapture(say, r.Capture, width)
	}

	say("")
	count := things(len(r.Checks), "check") + " made"
	if later > 0 {
		count += fmt.Sprintf(", %d with no answer yet that need nothing from you now", later)
		if later == 1 {
			count = strings.Replace(count, "that need ", "that needs ", 1)
		}
	}
	say(m.Indented("", count+". All of them, and why: "+command.Line("doctor "+WhyFlag), m.Dim, width)...)
	switch {
	case r.RunsUnasked && len(steps) == 0: // the step is at the top
	case r.RunsUnasked:
		say("", "Nothing is installed for you. After the steps, check again:")
		commands(pad, command.Line("doctor"))
	case len(steps) > 0:
		say("", "Nothing is installed for you. Do the steps in order, then check again:")
		commands(pad, command.Line("doctor"))
	case r.Next != "":
		before := "Everything is ready. Next:"
		if !anyPhone(r) {
			before = "Everything is ready. Connect a phone by its USB cable, then:"
		}
		for _, line := range r.Platforms {
			if line.Readiness == NotKnown {
				before = "Nothing found here stops a run. Next:"
			}
		}
		say("", m.Headline(ui.LevelGood, before))
		commands(pad, r.Next)
	}
	return write(w, b.String())
}

// withEveryStop is the report's steps, and a step for each check that stops a run and is in none of them: whatever a report
// was made of, what stops a run is never missing from this screen.
func withEveryStop(r Report) []Step {
	steps, settled := r.Steps, map[string]bool{}
	for _, s := range steps {
		for _, name := range s.Checks {
			settled[name] = true
		}
	}
	for _, c := range r.Checks {
		if c.Blocks() && !settled[c.Name] {
			steps = append(steps, ownStep(c))
		}
	}
	return steps
}

// inAStep says whether a step settles the check of that name.
func inAStep(steps []Step, name string) bool {
	for _, s := range steps {
		if slices.Contains(s.Checks, name) {
			return true
		}
	}
	return false
}

// anyPhone says whether a phone can run a test now: each one has a live-view check of its own.
func anyPhone(r Report) bool {
	for _, c := range r.Checks {
		if strings.HasPrefix(c.Name, "live view ") && c.OnlyIf == "" {
			return true
		}
	}
	return false
}

// look is a check that stops nothing and that a person may want to act on, in the three parts every problem is said in.
func look(c Check) ui.Problem {
	p := ui.Problem{Level: ui.LevelLook, What: c.Name + ": " + c.Detail, Why: WhatItStops(c), Do: c.Remedy}
	if c.Name == appiumLogLevelName {
		p.What = "Appium's own log may keep what your tests type, a password among it"
		p.Why = "Appium does not say how much it writes down, so this could not be read. If you started Appium as below, there is nothing to do."
		p.Do = "appium --address 127.0.0.1 --log-level info"
	}
	if c.State == Unknown && c.Name != appiumLogLevelName {
		p.What = c.Name + " could not be read: " + c.Detail
	}
	return p
}
