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
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// ── `nth-agent mcp` · `mcp setup` · `mcp log` ────────────────────────────────────────────────────────────────────────
//
// The person's own AI tool drives the Android phone on their desk. The AI tool starts `mcp` and talks to it on its standard input and
// output; there is no account, no port and no farm in it, and nothing leaves this computer but what the AI tool itself is answered.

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
	if inv.Subcommand == "log" {
		for _, flag := range []string{flagReadOnly, flagAppChanges, flagDevice, inventory.OfferUncabledFlag} {
			if inv.Bools[flag] || len(inv.Values[flag]) > 0 {
				return mistake(flag+" does nothing with mcp log", "leave it off: "+command.Line("mcp log"))
			}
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
	desk := &drive.Desk{
		Ask: android.Ask,
		Probe: func(ctx context.Context) inventory.Outcome {
			ctx, stop := context.WithTimeout(ctx, probeTimeout)
			defer stop()
			return probe.Outcome(ctx)
		},
		StillOffered: probe.StillOffered,
		Hold:         state.HoldPhone,
		Only:         inv.Values[flagDevice],
		ReadOnly:     inv.Bools[flagReadOnly],
		AppChanges:   inv.Bools[flagAppChanges],
		Says:         stderr,
		Now:          time.Now,
		ReadAhead:    true,
	}
	defer desk.LetGo()

	var who sync.Mutex
	caller := mcp.Caller{}
	server := &mcp.Server{Name: mcpsetup.Name, Title: "NthCase device agent", Version: version, Instructions: drive.Instructions, Tools: desk.Tools(),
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

// mcpSetup prints what to give each AI tool, with the limits typed here carried into it.
func mcpSetup(inv *invocation, stdout, stderr io.Writer) int {
	args := []string{"mcp"}
	for _, flag := range []string{flagReadOnly, flagAppChanges, inventory.OfferUncabledFlag} {
		if inv.Bools[flag] {
			args = append(args, flag)
		}
	}
	for _, serial := range inv.Values[flagDevice] {
		args = append(args, flagDevice, serial)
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
	if _, err := io.WriteString(stdout, mcpsetup.Text(runtime.GOOS, command.Served(executable, hasNpx, args...), old, first, m)); err != nil {
		refuse(stderr, inv.Bools["--no-color"], reportNotWritten(err))
		return 1
	}
	return exitOK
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

// clean is a name another program gave itself, fit for one line of a terminal and a log.
func clean(s string) string { return mcpsetup.Plain(s, 80) }
