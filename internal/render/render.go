// Package render turns outcomes into the two renderings that are part of this command's contract.
// Both are sealed: neither may collapse what the type separates.
package render

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/farm"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/liveview"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// LiveViewFor answers ONE usable phone's live view on this machine (liveview.Judge, in the command). nil = the caller
// established nothing about live views, and then nothing about them is printed — never a guess in either direction.
//
// ONLY USABLE PHONES GET THE LINE: a phone the probe could not offer cannot be leased, so whether a run on it could
// be watched is not a question anybody can ask yet; its own line already says what to do first.
type LiveViewFor func(platform inventory.Platform, id string) liveview.Availability

// jsonOutcome is the machine rendering. THE SHAPE IS THE CONTRACT:
//   - answered      → "devices" and "unusable" present (possibly empty — a real answer), no reason.
//   - could_not_ask → "devices" ABSENT (never []), "reason" and "remedy" present. Unknown is not
//     empty: HeartbeatRequest.UnusableDevices states the same rule on the farm's wire (null ≠ []).
//   - not_asked     → neither devices nor reason; the probe holds no opinion.
//
// A consumer can tell the three apart from "outcome" alone, without reading prose.
type jsonOutcome struct {
	Platform string        `json:"platform"`
	Outcome  string        `json:"outcome"`
	Devices  *[]jsonDevice `json:"devices,omitempty"`
	Unusable *[]jsonUnusab `json:"unusable,omitempty"`
	Reason   string        `json:"reason,omitempty"`
	Remedy   string        `json:"remedy,omitempty"`
	// Notes is what the probe said about single devices (inventory.DeviceNote), on an answered platform that said any: a phone
	// attached and not offered ("offered": false, with what to do), or one it could not judge.
	Notes *[]jsonNote `json:"notes,omitempty"`
}

type jsonNote struct {
	ID      string `json:"id"`
	Says    string `json:"says"`
	Offered bool   `json:"offered"`
	Remedy  string `json:"remedy,omitempty"`
}

type jsonDevice struct {
	ID           string        `json:"id"`
	Model        string        `json:"model,omitempty"`
	Manufacturer string        `json:"manufacturer,omitempty"`
	OsVersion    string        `json:"osVersion,omitempty"`
	FormFactor   string        `json:"formFactor,omitempty"`
	Platform     string        `json:"platform"`
	Emulator     bool          `json:"emulator,omitempty"`
	AVD          string        `json:"avd,omitempty"`
	LiveView     *jsonLiveView `json:"liveView,omitempty"`
}

// jsonLiveView is the same one line, machine-readable: available or not, the mirror port when it is, the sentence,
// and what an available answer did not check.
type jsonLiveView struct {
	Available bool   `json:"available"`
	Port      int    `json:"port,omitempty"`
	Reason    string `json:"reason"`
	Remedy    string `json:"remedy,omitempty"`
	Unchecked string `json:"unchecked,omitempty"`
}

type jsonUnusab struct {
	ID       string `json:"id"`
	State    string `json:"state"` // verbatim, lower-cased — never an enum, never "other"
	Remedy   string `json:"remedy"`
	Platform string `json:"platform"`
}

// JSON writes the machine rendering of all outcomes.
func JSON(w io.Writer, outcomes []inventory.Outcome, liveView LiveViewFor) error {
	payload := make([]jsonOutcome, 0, len(outcomes))
	for _, o := range outcomes {
		entry := jsonOutcome{Platform: string(o.Platform()), Outcome: o.KindString()}
		switch {
		case o.IsAnswered():
			devices := make([]jsonDevice, 0, len(o.Offerable()))
			for _, d := range o.Offerable() {
				device := jsonDevice{ID: d.ID, Model: d.Model, Manufacturer: d.Manufacturer, OsVersion: d.OsVersion, FormFactor: d.FormFactor, Platform: string(o.Platform()),
					Emulator: d.Emulator, AVD: d.AVD}
				if liveView != nil {
					judged := liveView(o.Platform(), d.ID)
					device.LiveView = &jsonLiveView{Available: judged.Available, Reason: judged.Reason, Remedy: judged.Remedy, Unchecked: judged.Unchecked}
					if judged.Available {
						device.LiveView.Port = int(judged.Port)
					}
				}
				devices = append(devices, device)
			}
			unusable := make([]jsonUnusab, 0, len(o.Unusable()))
			for _, u := range o.Unusable() {
				unusable = append(unusable, jsonUnusab{ID: u.ID, State: u.State, Remedy: u.Remedy, Platform: string(o.Platform())})
			}
			entry.Devices = &devices
			entry.Unusable = &unusable
			// A STATED BLIND SPOT rides the SAME keys as a failure's reason/remedy, because that is how the
			// farm's vocabulary carries it. The kind is what tells them apart — "answered" with a reason is a
			// caveat, "could_not_ask" with a reason is a failure — never the presence of the words.
			if o.HasCaveat() {
				entry.Reason = o.Reason()
				entry.Remedy = o.Remedy()
			}
			if len(o.Notes()) > 0 {
				notes := make([]jsonNote, 0, len(o.Notes()))
				for _, n := range o.Notes() {
					notes = append(notes, jsonNote{ID: n.Device.ID, Says: n.What, Offered: !n.Withheld(), Remedy: n.Do})
				}
				entry.Notes = &notes
			}
		case o.IsCouldNotAsk():
			// No devices key AT ALL — the injection this seals is `"devices": []` with no reason.
			entry.Reason = o.Reason()
			entry.Remedy = o.Remedy()
		case o.NotHereBecause() != "":
			// A platform this system cannot serve: not asked, and why, with nothing to do about it here.
			entry.Reason = o.NotHereBecause()
		}
		payload = append(payload, entry)
	}
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(payload)
}

// Human writes the reader's rendering, plain: no colour, folded at ui.ReportWidth. Styled is the same with the dressing
// the caller decided.
func Human(w io.Writer, outcomes []inventory.Outcome, liveView LiveViewFor) error {
	return Styled(w, ui.Mode{}, outcomes, liveView)
}

// Styled writes the reader's rendering (AN_AGENT_THAT_SPEAKS_PLAINLY): what each platform answered, first, a line each;
// then every phone in a small table — name, platform, OS, state in its colour, and the whole id, which is what `mcp --device` takes and
// last because an iPhone's is long; then each phone's live view;
// then every problem in the three parts every problem is said in.
//
// A probe that could not ask NEVER prints "no devices found": it prints what happened and what to do. An attached-but-
// unusable device is a row with its state and a problem with its remedy; a usable one carries its live view when the
// caller established it.
func Styled(w io.Writer, m ui.Mode, outcomes []inventory.Outcome, liveView LiveViewFor) error {
	return StyledFor(w, m, platforms.Decision{}, outcomes, liveView)
}

// StyledFor is Styled on a computer whose phones were decided (internal/platforms): a platform it is not for is one quiet
// line, and one nobody asked for that could not be checked is a look, never what stops this computer.
func StyledFor(w io.Writer, m ui.Mode, d platforms.Decision, outcomes []inventory.Outcome, liveView LiveViewFor) error {
	width := m.Report()
	var b strings.Builder
	say := func(lines ...string) {
		for _, line := range lines {
			b.WriteString(line + "\n")
		}
	}
	var rows [][]ui.Cell
	var views, problems []string
	// TEXT FROM OUTSIDE IS MADE FIT FOR A TERMINAL FIRST (WHAT_A_LEASE_CAN_ASK): a phone's name, id, OS and state are the
	// phone's or its tool's words, and an escape code in one would drive the reader's terminal. one is for a value that
	// stands in a cell or a sentence; text keeps its own line breaks.
	one, text := farm.OneLineForTerminal, farm.ForTerminal
	// WHERE NOBODY SAID WHAT THIS COMPUTER IS FOR, WHAT IS ATTACHED SAYS IT: a platform with a phone comes first, and how to connect one of the
	// other kind is said only when there is none at all.
	anyPhone := false
	if !d.Decided() {
		outcomes = slices.Clone(outcomes)
		slices.SortStableFunc(outcomes, func(a, b inventory.Outcome) int { return cmp.Compare(noPhone(a), noPhone(b)) })
		anyPhone = len(outcomes) > 0 && noPhone(outcomes[0]) == 0
	}
	for _, o := range outcomes {
		platform, system := platforms.Name(o.Platform()), PlatformName(o.Platform()) // a line says iPhone; the PLATFORM column, iOS
		switch {
		case o.NotHereBecause() != "", o.IsNotAsked() && d.Decided():
			say(m.Marked(ui.MarkNote, d.Quiet(o.Platform(), o.NotHereBecause()), m.Dim, width)...)
		case o.IsNotAsked():
			say(m.Marked(ui.MarkNote, platform+": not checked on this host (the probe is switched off — this is not a report about your devices).", m.Dim, width)...)
		case o.IsCouldNotAsk() && d.Beside(o.Platform()):
			say(m.Marked(ui.MarkNote, platform+": "+d.NotChecked(), m.Dim, width)...)
		case o.IsCouldNotAsk() && !d.Decided():
			problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelLook, What: platform + ": could not check — " + text(o.Reason()),
				Why: mattersOnlyIf(o.Platform()),
				Do:  text(o.Remedy())}, width, false)...)
			say(m.Marked(ui.MarkLook, platform+": could not check", m.Look, width)...)
		case o.IsCouldNotAsk():
			problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelStop, What: platform + ": could not check — " + text(o.Reason()),
				Why: "No " + platform + " phone on this machine can be listed or offered until this is fixed.", Do: text(o.Remedy())}, width, false)...)
			say(m.Marked(ui.MarkStop, platform+": could not check", m.Stop, width)...)
		case len(o.Offerable()) == 0 && len(o.Unusable()) == 0 && len(o.LeftOut()) == 0 && len(o.Notes()) == 0:
			say(m.Marked(ui.MarkNote, platform+": no devices attached (checked — this is an answer, not a failure).", m.Dim, width)...)
			if o.Platform() == inventory.Android && !d.Decided() && !anyPhone { // nobody said what it is for: a person's first minute
				say(m.DoLine(strings.Repeat(" ", m.GutterWidth()), android.NoPhone, width)...)
			}
		default:
			mark := ui.MarkOK
			if len(o.Offerable()) == 0 {
				mark = ui.MarkLook
			}
			say(m.Marked(mark, fmt.Sprintf("%s: %d usable, %d attached but unusable", platform, len(o.Offerable()), len(o.Unusable())), nil, width)...)
			// WHAT THE PROBE SAID ABOUT SINGLE PHONES (inventory.DeviceNote): one it took out — locked behind its code — is a row
			// and a problem, like a phone adb cannot use; one it could not judge, and still offers, is a note.
			for _, n := range o.Notes() {
				if !n.Withheld() {
					say(m.Marked(ui.MarkNote, text(n.What), m.Dim, width)...)
					continue
				}
				shown := n.Device
				shown.Model, shown.ID, shown.AVD = one(shown.Model), one(shown.ID), one(shown.AVD)
				state := one(n.State)
				if state == "" {
					state = "not offered"
				}
				rows = append(rows, []ui.Cell{{Text: shown.Name()}, {Text: system}, {Text: orDash(one(n.Device.OsVersion))}, {Text: "left out: " + state, Paint: m.Look}, {Text: shown.ID}})
				problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelLook, What: text(n.What), Why: text(n.Why), Do: text(n.Do)}, width, false)...)
			}
			for _, d := range o.Offerable() {
				// The phone's own words made fit first, then named by the one rule (inventory.Offerable.Name): an emulator by its
				// virtual device's name, any other phone by its model, or its id.
				shown := d
				shown.Model, shown.ID, shown.AVD = one(d.Model), one(d.ID), one(d.AVD)
				name, kind := shown.Name(), system
				if d.Emulator {
					// AN EMULATOR ON THIS MACHINE is offered like a phone on the cable, and said to be one: "emulator" beside
					// the platform.
					kind = system + " emulator"
				}
				rows = append(rows, []ui.Cell{{Text: name}, {Text: kind}, {Text: orDash(one(d.OsVersion))}, {Text: "ready to offer", Paint: m.Good}, {Text: shown.ID}})
				if liveView == nil {
					continue
				}
				judged := liveView(o.Platform(), d.ID)
				if judged.Available || judged.Remedy == "" {
					views = append(views, name)
					views = append(views, m.Indented("  ", "live view: "+text(judged.Line()), m.Dim, width)...)
					continue
				}
				// A LIVE VIEW THAT CANNOT OPEN is a problem like any other: what, why, and what to do on this system.
				problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelLook, What: name + ": no live view — " + text(judged.Reason),
					Why: "Runs on it are still driven; nobody can watch them live.", Do: text(judged.Remedy)}, width, false)...)
			}
			for _, u := range o.Unusable() {
				rows = append(rows, []ui.Cell{{Text: deviceName("", one(u.ID))}, {Text: system}, {Text: "—"}, {Text: "left out: " + one(u.State), Paint: m.Stop}, {Text: one(u.ID)}})
				problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelStop, What: fmt.Sprintf("%s %s is %s", onePhone(o.Platform()), one(u.ID), one(u.State)),
					Why: "It is not offered for runs until you do this.", Do: text(u.Remedy)}, width, false)...)
			}
			// NOT ON THE CABLE (A_MACHINE_THAT_STAYS_THE_CUSTOMERS, decision 1): seen, ready, and not offered.
			for _, d := range o.LeftOut() {
				rows = append(rows, []ui.Cell{{Text: deviceName("", one(d.ID))}, {Text: system}, {Text: "—"}, {Text: "left out: not on a USB cable", Paint: m.Look}, {Text: one(d.ID)}})
				problems = append(problems, m.Problem(ui.Problem{Level: ui.LevelLook, What: fmt.Sprintf("%s %s is %s", onePhone(o.Platform()), one(d.ID), one(d.How)),
					Why: "The agent offers phones on a USB cable and the emulators on this machine, so this one is left out.",
					Do:  "connect it by USB cable, or offer it too: start connect with " + inventory.OfferUncabledFlag}, width, false)...)
			}
			// The platform ANSWERED and still has something it could not establish. Never worded as "could not check", which is a
			// failure. On Android it is that an install may wait for a tap, said in two lines: the whole of it is doctor --why's
			// (ONE_LINE_ABOUT_INSTALLS). Who is shown it is the command's to decide (runDevices).
			if o.HasCaveat() {
				what, do := text(o.Reason()), text(o.Remedy())
				if o.Platform() == inventory.Android {
					what, do = android.InstallMayAsk, android.InstallMayAskDo
				}
				problems = append(problems, m.Marked(ui.MarkLook, platform+": "+what, m.Look, width)...)
				problems = append(problems, m.DoLine(strings.Repeat(" ", m.GutterWidth()), do, width)...)
			}
		}
	}
	if len(rows) > 0 {
		say("")
		say(m.Table("", []string{"NAME", "PLATFORM", "OS", "STATE", "ID"}, rows)...)
	}
	if len(views) > 0 {
		say("")
		say(views...)
	}
	if len(problems) > 0 {
		say("")
		say(problems...)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// noPhone is 0 for a platform that has a phone to show, usable or not, and 1 for any other.
func noPhone(o inventory.Outcome) int {
	if o.IsAnswered() && len(o.Offerable())+len(o.Unusable())+len(o.LeftOut())+len(o.Notes()) > 0 {
		return 0
	}
	return 1
}

// mattersOnlyIf is said of a platform nobody asked for that could not be checked. An AI tool uses Android phones too.
func mattersOnlyIf(p inventory.Platform) string {
	if p == inventory.Android {
		return "This matters only if you use Android phones on this computer, for tests or from your AI tool."
	}
	return "This matters only if you test " + platforms.Phones(p) + " on this computer."
}

// onePhone is one phone of p, before its id: "Android phone", "iPhone".
func onePhone(p inventory.Platform) string {
	if p == inventory.IOS {
		return platforms.Name(p)
	}
	return platforms.Name(p) + " phone"
}

// PlatformName is a platform as a person writes it: Android, iOS.
func PlatformName(p inventory.Platform) string {
	switch p {
	case inventory.Android:
		return "Android"
	case inventory.IOS:
		return "iOS"
	}
	return string(p)
}

// deviceName is what a person calls a phone: its model, or, with none, its id — the ends of a long one, which is enough to
// tell two phones apart on one desk (the whole id is in every problem line about it, and in --json). inventory.ShownName is
// its one home.
func deviceName(model, id string) string { return inventory.ShownName(model, id) }

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ExitCode: 0 means "I established the truth", not "I finished running". Answered-with-zero-devices is
// a success; every-probe-failed is not. NotAsked alone is not an answer either — nobody asked anyone.
func ExitCode(outcomes []inventory.Outcome) int {
	for _, o := range outcomes {
		if o.IsAnswered() {
			return 0
		}
	}
	return 1
}
