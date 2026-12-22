package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/account"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// ── `nth-agent mcp` · `mcp setup` · `mcp log` · `mcp unlink` ───────────────────────────────────────────────────────────
//
// The person's own AI tool drives the Android phone on their desk, or looks at an iOS simulator that is open on their Mac. The AI tool starts
// `mcp` and talks to it on its standard input and output; there is no port and no farm in it, and nothing leaves this computer but what the AI
// tool itself is answered. THE ONE EXCEPTION is save_test, which a person asks for: it links this computer to their NthCase workspace and sends the steps of a test there (internal/account).

// The flags of mcp, spelled once.
const (
	flagReadOnly   = "--read-only"
	flagAppChanges = "--allow-app-changes"
	flagDevice     = "--device"
)

func runMcp(inv *invocation, stdin io.Reader, stdout, stderr io.Writer) int {
	noColor := inv.Bools["--no-color"]
	mistake := func(what, do string) int {
		refuse(stderr, noColor, ui.Problem{What: what, Why: nothingRan, Do: do})
		return exitMistake
	}
	if inv.Bools["--json"] && inv.Subcommand != "log" {
		return mistake("--json is for mcp log", "run "+command.Line("mcp log --json"))
	}
	if word := inv.Subcommand; word == "log" || word == "unlink" {
		for _, flag := range []string{flagReadOnly, flagAppChanges, flagDevice, inventory.OfferUncabledFlag} {
			if inv.Bools[flag] || len(inv.Values[flag]) > 0 {
				return mistake(flag+" does nothing with mcp "+word, "leave it off: "+command.Line("mcp "+word))
			}
		}
		if word == "unlink" {
			return mcpUnlink(inv, stdout, stderr)
		}
		return mcpLog(inv, stdout, stderr)
	}
	if inv.Bools[flagReadOnly] && inv.Bools[flagAppChanges] {
		return mistake(flagReadOnly+" and "+flagAppChanges+" ask for opposite things", "use one of them")
	}
	for _, serial := range inv.Values[flagDevice] {
		if !drive.IsSerial(serial) {
			return mistake(fmt.Sprintf("%q is not a phone's id", serial), "use an id that "+command.Line("devices")+" shows")
		}
	}
	if inv.Subcommand == "setup" {
		return mcpSetup(inv, stdout, stderr)
	}
	if ui.AtTerminal(stdin, stdout) {
		refuse(stderr, noColor, ui.Problem{What: "your AI tool starts this command, not you", Why: "It talks to the AI tool, not to a person.",
			Do: "run " + command.Line("mcp setup") + " to connect your AI tool"})
		return exitMistake
	}
	return mcpServe(inv, stdin, stdout, stderr)
}

// mcpServe answers one AI tool until it goes.
func mcpServe(inv *invocation, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	uncabled := inv.Bools[inventory.OfferUncabledFlag]
	probe := android.Probe{Run: android.AdbRunner, Enabled: true, Confirmations: android.NewInstallConfirmations(), OfferUncabled: uncabled}
	helper := simulatorHelper()
	simulators := &simulator.Driver{Mac: simulator.Here(helper), IPhones: simulator.Attached(helper), SetUp: setupForAITools(), Crashes: crashReports()}
	defer simulators.Close()
	phones := &drive.Android{
		Ask: android.Ask,
		Probe: func(ctx context.Context) inventory.Outcome {
			ctx, stop := context.WithTimeout(ctx, probeTimeout)
			defer stop()
			return probe.Outcome(ctx)
		},
		StillOffered: probe.StillOffered,
		Now:          time.Now,
		ReadAhead:    true,
	}
	desk := &drive.Desk{
		Driver:     phones,
		Also:       []drive.Driver{simulators},                    // when the AI tool asks for them
		Hold:       phones.Hold(simulators.Hold(state.HoldPhone)), // by its own id, as connect claims it
		Only:       inv.Values[flagDevice],
		ReadOnly:   inv.Bools[flagReadOnly],
		AppChanges: inv.Bools[flagAppChanges],
		Says:       stderr,
		Now:        time.Now,
		Account:    &account.Account{Folder: stateFolder(), Version: version},
	}
	defer desk.LetGo()

	var who sync.Mutex
	caller := mcp.Caller{}
	server := &mcp.Server{Name: mcpsetup.Name, Title: "NthCase device agent", Version: version, Instructions: instructions(iosHere(ctx, helper)), Tools: desk.Tools(),
		Heard: func(c mcp.Caller) { who.Lock(); caller = c; who.Unlock() }}
	if folder := stateFolder(); folder != "" {
		log := &sessionlog.Log{Folder: sessionlog.Folder(folder), Now: time.Now, Session: func() sessionlog.Session {
			who.Lock()
			defer who.Unlock()
			return sessionlog.Session{Agent: version, AITool: clean(caller.Name + " " + caller.Version), Protocol: caller.Protocol,
				ReadOnly: desk.ReadOnly, AppChanges: desk.AppChanges}
		}}
		defer log.Close()
		desk.Log = log
	}
	if err := server.Serve(ctx, stdin, stdout); err != nil {
		refuse(stderr, inv.Bools["--no-color"], ui.Problem{What: "the AI tool's messages could not be read: " + err.Error(), Why: "The session ended.",
			Do: "restart the AI tool"})
		return 1
	}
	return exitOK
}

// simulatorHelper is what this agent knows of this computer's iOS simulators. Only a Mac has any, and everywhere else it answers so.
func simulatorHelper() *simhelper.Helper {
	configDir, _ := state.ConfigDir() // "" is a folder nothing can be kept in, which a build then says
	return simhelper.New(configDir, version)
}

// iosFor is what `mcp` and `mcp setup` say of iPhones and iOS simulators on this computer.
type iosFor int

const (
	iosUnsaid     iosFor = iota // no word of them: this is no Mac, or somebody set it for Android phones alone
	iosNeedsXcode               // a Mac that can use them once it has Xcode
	iosWithXcode
)

// iosOn is which of them it is. With Xcode it is said whatever was chosen, as before 0.10.1; without, by doctor's rule (Report.ForSimulators).
func iosOn(xcode bool, system string, d platforms.Decision) iosFor {
	switch {
	case xcode:
		return iosWithXcode
	case system != "darwin" || d.Decided() && !d.For(inventory.IOS):
		return iosUnsaid
	}
	return iosNeedsXcode
}

// iosHere is iosOn for this computer.
func iosHere(ctx context.Context, helper *simhelper.Helper) iosFor {
	return iosOn(helper.HasXcode(ctx), thisSystem, settledPlatforms(thisSystem == "darwin"))
}

// instructions is what an AI tool is told once.
//
// ON A MAC WITHOUT XCODE IT IS TOLD OF IPHONES TOO. A person asks it about their iPhone first, and reads doctor only when it sends them there. Told
// of Android phones alone, it called devices for those and answered with how to install adb. With these words it asks for platform ios, and the
// answer to that is the step: install Xcode (simhelper.ErrNoXcode). Android is still what it asks for when nobody says iPhone.
func instructions(ios iosFor) string {
	if ios == iosUnsaid {
		return drive.Instructions
	}
	return simulator.Instructions
}

// setupText is the answer of `mcp setup`, by the same rule.
func setupText(ios iosFor, system string, served, old []string, first string, m ui.Mode) string {
	switch ios {
	case iosWithXcode:
		return mcpsetup.TextWithSimulators(served, old, first, m)
	case iosNeedsXcode:
		return mcpsetup.TextWithoutXcode(served, old, first, m)
	}
	return mcpsetup.Text(system, served, old, first, m)
}

// crashReports is where macOS keeps the reports of this account's apps that crashed, those on a simulator too.
func crashReports() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Logs", "DiagnosticReports")
}

// idForAITools is the id an AI tool is given for the device a person calls name. mcpsetup.Text prints a line of settings, which an AI tool may read.
func idForAITools(name string) string {
	if id := simulator.IDOf(name); (&simulator.Driver{}).Owns(id) {
		return id
	}
	return (&drive.Android{}).IDOf(name)
}

// mcpSetup prints what to give each AI tool, with the limits typed here carried into it.
func mcpSetup(inv *invocation, stdout, stderr io.Writer) int {
	args := []string{"mcp"}
	for _, flag := range []string{flagReadOnly, flagAppChanges, inventory.OfferUncabledFlag} {
		if inv.Bools[flag] {
			args = append(args, flag)
		}
	}
	for _, serial := range inv.Values[flagDevice] {
		args = append(args, flagDevice, idForAITools(serial))
	}
	executable, _ := os.Executable()
	_, err := exec.LookPath("npx")
	hasNpx := err == nil || command.This().Started == command.StartedByNpx
	old := mcpsetup.OldEntries(runtime.GOOS, func(name string) string {
		if name == "%APPDATA%" {
			return os.Getenv("APPDATA")
		}
		home, _ := os.UserHomeDir()
		return home
	})
	first := ""
	if computer := android.ThisMachine(); !android.HasAdb(computer) {
		first = android.NoAdb + " " + android.InstallAdb(computer).Sentence()
	}
	m := ui.For(stdout, ui.Asked{NoColor: inv.Bools["--no-color"]})
	served := command.Served(executable, hasNpx, args...)
	if _, err := io.WriteString(stdout, setupText(iosHere(context.Background(), simulatorHelper()), runtime.GOOS, served, old, first, m)); err != nil {
		refuse(stderr, inv.Bools["--no-color"], reportNotWritten(err))
		return 1
	}
	return exitOK
}

// aiToolMayInstall says whether the last AI tool that used a phone here could install apps (--allow-app-changes), by this agent's own record of
// that session. AN AI TOOL'S SETTINGS FILE IS NOT READ FOR IT: it may hold the tokens of other servers. An AI tool that has not used a phone
// yet is not known of, and its person hears of a waiting install from the install itself (internal/drive/install.go).
func aiToolMayInstall() bool {
	folder := stateFolder()
	if folder == "" {
		return false
	}
	last, err := sessionlog.Last(sessionlog.Folder(folder))
	return err == nil && last.Session.AppChanges
}

// mcpLog shows the last session an AI tool had with a phone here.
func mcpLog(inv *invocation, stdout, stderr io.Writer) int {
	noColor := inv.Bools["--no-color"]
	folder := stateFolder()
	if folder == "" {
		refuse(stderr, noColor, ui.Problem{What: "this account's configuration folder could not be found", Why: "The sessions are kept in it.", Do: "set HOME, then try again"})
		return 1
	}
	last, err := sessionlog.Last(sessionlog.Folder(folder))
	switch {
	case errors.Is(err, sessionlog.ErrNone):
		if inv.Bools["--json"] {
			fmt.Fprintln(stdout, "null")
			return exitOK
		}
		fmt.Fprintf(stdout, "No AI tool has used a phone here yet. To connect one, run %s\n", command.Line("mcp setup"))
		return exitOK
	case err != nil:
		refuse(stderr, noColor, ui.Problem{What: "the last session could not be read: " + err.Error(), Why: "What the AI tool did cannot be shown.", Do: "check that your account can read that file"})
		return 1
	}
	if inv.Bools["--json"] {
		e := json.NewEncoder(stdout)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		err = e.Encode(last)
	} else {
		_, err = io.WriteString(stdout, mcpsetup.LogText(last, time.Local, command.Line("mcp log --json"), ui.For(stdout, ui.Asked{NoColor: noColor})))
	}
	if err != nil {
		refuse(stderr, noColor, reportNotWritten(err))
		return 1
	}
	return exitOK
}

// mcpUnlink ends this computer's link to a workspace, which save_test made.
func mcpUnlink(inv *invocation, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done, err := (&account.Account{Folder: stateFolder(), Version: version}).Unlink(ctx)
	if err != nil {
		refuse(stderr, inv.Bools["--no-color"], ui.Problem{What: "the link could not be removed: " + err.Error(), Why: "This computer may still be able to save tests in NthCase.",
			Do: "check that your account can delete " + account.FileName + " in " + stateFolder() + ", then run " + command.Line("mcp unlink") + " again"})
		return 1
	}
	if _, err := io.WriteString(stdout, unlinkedText(done)); err != nil {
		refuse(stderr, inv.Bools["--no-color"], reportNotWritten(err))
		return 1
	}
	return exitOK
}

func unlinkedText(done account.Unlinked) string {
	if !done.Was {
		return "This computer is not linked to NthCase.\n"
	}
	workspace := done.Workspace
	if workspace == "" {
		workspace = "NthCase" // its name is not known
	}
	text := "This computer is no longer linked to " + workspace + ".\n"
	if !done.Told {
		text += "NthCase could not be told, so it may still list this computer. To remove it there, open Settings > Connected apps on nthcase.com.\n"
	}
	return text
}

// clean is a name another program gave itself, fit for one line of a terminal and a log.
func clean(s string) string { return mcpsetup.Plain(s, 80) }
