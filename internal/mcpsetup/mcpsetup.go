// Package mcpsetup writes what a person reads about `nth-agent mcp`: how to connect each AI tool, and what one did.
//
// EACH FORMAT IS THE AI TOOL'S OWN, read from its public documentation on 2026-12-18:
//   - Claude Code: code.claude.com/docs/en/mcp (--scope user, so it works in every project)
//   - Codex: learn.chatgpt.com/docs/extend/mcp
//   - Claude Desktop: modelcontextprotocol.io/docs/2026-07-28/develop/connect-local-servers
//   - Grok Build, which was Cursor until 2026-11-30: docs.grok.com/build/agents-window/mcp, read on 2026-12-22. Its file and its JSON are Cursor's
//   - VS Code with Copilot: code.visualstudio.com/docs/agents/reference/mcp-configuration
package mcpsetup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/sessionlog"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// Name is what each AI tool calls this server, and what the server calls itself.
//
// IT IS NOT A NAME NTHCASE'S HOSTED SERVER HAS, IN ANY CASE (A_NAME_OF_ITS_OWN). 0.7.0 called this one OldName. Cursor takes server
// names without regard to case, so for a person who had the hosted server as "NthCase" it opened that one and added nothing.
const Name = "nthcase-phone"

// OldName is what 0.7.0 called it.
const OldName = "nthcase"

// Text is the whole answer of `mcp setup`: the line or the file for each AI tool, which starts served. old names the files that still
// have this server under its old name (OldEntries), and first is what to do before any of it, "" when there is nothing: adb's install
// step, on a computer that has none.
func Text(system string, served, old []string, first string, m ui.Mode) string {
	return text(system, served, old, first, "", false, m)
}

// TextWithoutXcode is Text on a Mac without Xcode, with one line more: an iPhone or an iOS simulator can be used too, and what comes first for those.
// It is above adb's step, so that somebody with an iPhone does not install adb for nothing.
func TextWithoutXcode(served, old []string, first string, m ui.Mode) string {
	return text("darwin", served, old, first, "It "+simhelper.IOSToo, false, m)
}

// TextWithSimulators is Text on a Mac with Xcode, where an AI tool can use an iOS simulator too.
func TextWithSimulators(served, old []string, first string, m ui.Mode) string {
	return text("darwin", served, old, first, "", true, m)
}

func text(system string, served, old []string, first, too string, simulators bool, m ui.Mode) string {
	var b strings.Builder
	say := func(s string) { b.WriteString(s + "\n") }
	if simulators {
		say(m.Bold("Let your AI tool use the phone or simulator on this computer"))
	} else {
		say(m.Bold("Let your AI tool use the Android phone on this computer"))
	}
	if too != "" {
		say(strings.Join(ui.Fold(too, "", "", m.Report()), "\n"))
	}
	if first != "" {
		say("\n" + strings.Join(ui.Fold(first, "", "", m.Report()), "\n") + "\n")
	}
	say("Find your tool, and do that one step.")
	for _, add := range []struct{ tool, line string }{
		{"Claude Code", "claude mcp add --scope user " + Name + " -- "},
		{"Codex", "codex mcp add " + Name + " -- "},
	} {
		say("\n" + m.Bold(add.tool) + " — run:")
		say("  " + add.line + shellLine(system, served))
	}
	for _, file := range files(system) {
		say("\n" + m.Bold(file.tool) + " — put this in " + file.path + file.then + ":")
		say(indent(block(served, file.typed, file.allTools)))
	}
	say("\n" + `If the file already has "mcpServers", add only the "` + Name + `" part inside it.`)
	if len(old) > 0 {
		say(`You added this before, under its old name. Take the "` + OldName + `" part out of ` + strings.Join(old, " and ") + ".")
	}
	if simulators {
		say("On an iOS simulator, the first use puts a small helper app on it. Closing your AI tool removes it.")
		say("A real iPhone needs that app first. Connect it and run: " + command.Line("setup-ios"))
		say("Use a test account on both: Apple's own log can keep a password that is typed.")
	}
	say(`Then ask your AI tool: "What is on my phone's screen?"`)
	say("\nWhile it uses the phone, your AI tool sees everything on the phone's screen: names, messages\n" +
		"and notifications too. It sends what it reads to its own provider.")
	say("To stop it, close the AI tool. It also lets the phone go after five minutes without use.")
	say("It can type only what an English keyboard has. Type other letters, such as ş or é, on the phone.")
	say("\nIf it finds no phone:          " + command.Line("doctor"))
	say("To see what it did:            " + command.Line("mcp log"))
	say("To let it look and not touch:  " + command.Line("mcp setup --read-only"))
	say("To unlink it from NthCase:     " + command.Line("mcp unlink"))
	return b.String()
}

type file struct {
	tool, path, then string
	typed, allTools  bool
}

func files(system string) []file {
	desktop, home, slash := "~/.config/Claude/claude_desktop_config.json", "~", "/"
	switch system {
	case "darwin":
		desktop = "~/Library/Application Support/Claude/claude_desktop_config.json"
	case "windows":
		desktop, home, slash = `%APPDATA%\Claude\claude_desktop_config.json`, "%USERPROFILE%", `\`
	}
	return []file{
		{tool: "Claude Desktop", path: desktop, then: " (Settings > Developer > Edit Config opens it), then quit and reopen Claude"},
		{tool: "Grok Build (formerly Cursor)", path: strings.Join([]string{home, ".cursor", "mcp.json"}, slash), typed: true},
		{tool: "VS Code with Copilot", path: strings.Join([]string{home, ".copilot", "mcp-config.json"}, slash), typed: true, allTools: true},
	}
}

// OldEntries is which of the files `mcp setup` names still start this agent under OldName, each as it is written there. folder gives the
// folder that a path's first part ("~", "%APPDATA%") stands for, or "".
//
// IT ONLY READS, AND ONLY THE FILES, which is quick and starts nothing. Claude Code and Codex are not asked: `claude mcp get` starts
// the server to see whether it answers. The README says how to remove it there. A file that is missing or cannot be read says nothing,
// and neither does an entry of that name that is not this agent: a person may have called the hosted server so.
func OldEntries(system string, folder func(string) string) []string {
	var old []string
	for _, file := range files(system) {
		parts := strings.FieldsFunc(file.path, func(r rune) bool { return r == '/' || r == '\\' })
		root := folder(parts[0])
		if root == "" {
			continue
		}
		held, err := os.ReadFile(filepath.Join(append([]string{root}, parts[1:]...)...))
		if err != nil {
			continue
		}
		var read struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		var entry struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		if json.Unmarshal(held, &read) != nil || json.Unmarshal(read.MCPServers[OldName], &entry) != nil {
			continue
		}
		isAgent := func(word string) bool {
			return strings.Contains(word, command.Package) || strings.Contains(word, command.Program)
		}
		if slices.Contains(entry.Args, "mcp") && slices.ContainsFunc(append(entry.Args, entry.Command), isAgent) {
			old = append(old, file.path)
		}
	}
	return old
}

// block is the JSON one tool's file holds.
func block(served []string, typed, allTools bool) string {
	quote := func(v any) string {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		return strings.TrimSpace(b.String())
	}
	args := make([]string, len(served)-1)
	for i, a := range served[1:] {
		args[i] = quote(a)
	}
	lines := []string{`"command": ` + quote(served[0]), `"args": [` + strings.Join(args, ", ") + `]`}
	if typed {
		lines = append([]string{`"type": "stdio"`}, lines...)
	}
	if allTools {
		lines = append(lines, `"tools": ["*"]`)
	}
	return "{\n  \"mcpServers\": {\n    \"" + Name + "\": {\n      " + strings.Join(lines, ",\n      ") + "\n    }\n  }\n}"
}

func indent(s string) string { return "  " + strings.ReplaceAll(s, "\n", "\n  ") }

// shellLine is words as they are typed in a shell of that system. Only this program's own path may need quotes.
func shellLine(system string, words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w
		if strings.ContainsFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_./@:+", r)
		}) {
			switch {
			case system == "windows" && !strings.ContainsAny(w, " &()^%'"):
			case system == "windows":
				out[i] = `"` + w + `"`
			default:
				out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
			}
		}
	}
	return strings.Join(out, " ")
}

// LogText is the last session as a person reads it: who, when, and a numbered line for each thing done.
func LogText(read sessionlog.Read, zone *time.Location, whole string, m ui.Mode) string {
	var b strings.Builder
	who := Plain(read.Session.AITool, 80)
	if who == "" {
		who = "An AI tool"
	}
	b.WriteString(m.Bold(fmt.Sprintf("%s, %s", who, read.Session.Started.In(zone).Format("2006-01-02 15:04"))) + "\n")
	width := len(strconv.Itoa(len(read.Entries)))
	for i, e := range read.Entries {
		mark := strings.Repeat(" ", m.GutterWidth())
		if !e.OK {
			mark = m.Gutter(ui.MarkLook)
		}
		// THE NUMBER IS THE ONE test_steps GIVES THE SAME ACTION, so "step 7" is one thing to the person and to the AI tool.
		fmt.Fprintf(&b, "%s%*d  %s  %s  %s\n", mark, width, i+1, e.At.In(zone).Format("15:04:05"), fmt.Sprintf("%-10s", e.Tool), Plain(e.Told, 240))
	}
	if len(read.Entries) == 0 {
		b.WriteString("  It did nothing.\n")
	}
	if read.Full {
		b.WriteString("  This file is full: what came later is not in it.\n")
	}
	b.WriteString("\nKept on this computer only: " + read.Path + "\nEvery detail: " + whole + "\n")
	return b.String()
}

// Plain is text from outside this program, on one line, with nothing in it that a terminal would obey.
func Plain(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most-1]) + "…"
	}
	return s
}
