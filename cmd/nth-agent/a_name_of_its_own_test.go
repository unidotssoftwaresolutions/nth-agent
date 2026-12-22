package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// A_NAME_OF_ITS_OWN. On 2026-12-19 "Add to Cursor" added nothing: 0.7.0 called this server "nthcase", the person had NthCase's hosted
// server as "NthCase", and Cursor takes the two for one.

// hostedNames is every name a person may have NthCase's hosted server under, and where it comes from. Read on 2026-12-19.
var hostedNames = map[string]string{
	"nth":     "nthcase.com/docs/mcp: the claude mcp add command, and the JSON for a server on your own machine",
	"NthCase": "nthcase.com/docs/mcp: the name to type in ChatGPT, and what its steps for Claude call the connector",
	"nthcase": "the name of NthCase's command-line package, and what a person types by hand",
	"nth-mcp": "the name NthCase keeps for the same server as a package",
}

var (
	addedByCommand = regexp.MustCompile(`(?m)^  (claude|codex) mcp add (?:--scope user )?(\S+) -- `)
	addedByFile    = regexp.MustCompile(`"mcpServers": \{\s+"([^"]+)": \{`)
)

func TestNoAIToolTakesThisServerForTheHostedOne(t *testing.T) {
	if mcpsetup.Name != "nthcase-phone" {
		t.Fatalf("the name is %q: people have added nthcase-phone, and NthCase's docs print it", mcpsetup.Name)
	}
	for _, system := range []string{"darwin", "linux", "windows"} {
		text := mcpsetup.Text(system, []string{"npx", "-y", "nthcase-agent@latest", "mcp"}, nil, "", ui.Mode{})
		var printed []string
		for _, m := range addedByCommand.FindAllStringSubmatch(text, -1) {
			printed = append(printed, m[2])
		}
		for _, m := range addedByFile.FindAllStringSubmatch(text, -1) {
			printed = append(printed, m[1])
		}
		if len(printed) != 5 { // Claude Code, Codex, Claude Desktop, Grok Build, VS Code with Copilot
			t.Fatalf("%s: %d names read, for five AI tools: %q\n%s", system, len(printed), printed, text)
		}
		for _, name := range printed {
			if name != mcpsetup.Name {
				t.Errorf("%s: an AI tool is given the name %q, not %q", system, name, mcpsetup.Name)
			}
			for hosted, from := range hostedNames {
				if strings.EqualFold(name, hosted) {
					t.Errorf("%s: %q is the hosted server's name %q in a tool that ignores case (%s)", system, name, hosted, from)
				}
			}
		}
	}
}

// The entry 0.7.0 gave each tool, as its file holds it, and what else a person may have under that name.
const (
	oldEntry       = `{"mcpServers": {"other": {"command": "x"}, "nthcase": {"type": "stdio", "command": "npx", "args": ["-y", "nthcase-agent@latest", "mcp", "--read-only"]}}}`
	oldOwnProgram  = `{"mcpServers": {"nthcase": {"command": "C:\\tools\\nth-agent.exe", "args": ["mcp"]}}}`
	hostedByURL    = `{"mcpServers": {"nthcase": {"url": "https://mcp.nthcase.com/mcp"}}}`
	hostedByBridge = `{"mcpServers": {"nthcase": {"command": "npx", "args": ["mcp-remote", "https://mcp.nthcase.com/mcp"]}}}`
	newEntry       = `{"mcpServers": {"NthCase": {"url": "https://mcp.nthcase.com/mcp"}, "nthcase-phone": {"command": "npx", "args": ["-y", "nthcase-agent@latest", "mcp"]}}}`
)

func put(t *testing.T, text string, path ...string) {
	t.Helper()
	file := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTheOldEntryIsFoundInEachToolsFile(t *testing.T) {
	for system, want := range map[string][]string{
		"darwin":  {"~/Library/Application Support/Claude/claude_desktop_config.json", "~/.cursor/mcp.json", "~/.copilot/mcp-config.json"},
		"linux":   {"~/.config/Claude/claude_desktop_config.json", "~/.cursor/mcp.json", "~/.copilot/mcp-config.json"},
		"windows": {`%APPDATA%\Claude\claude_desktop_config.json`, `%USERPROFILE%\.cursor\mcp.json`, `%USERPROFILE%\.copilot\mcp-config.json`},
	} {
		home, roaming := t.TempDir(), t.TempDir()
		folder := func(name string) string {
			return map[string]string{"~": home, "%USERPROFILE%": home, "%APPDATA%": roaming}[name]
		}
		desktop := map[string][]string{"darwin": {home, "Library", "Application Support"}, "linux": {home, ".config"}, "windows": {roaming}}[system]
		desktop = append(desktop, "Claude", "claude_desktop_config.json")

		if got := mcpsetup.OldEntries(system, folder); len(got) != 0 {
			t.Fatalf("%s, with no file: %q", system, got)
		}
		put(t, oldEntry, desktop...)
		put(t, oldOwnProgram, home, ".cursor", "mcp.json")
		put(t, oldEntry, home, ".copilot", "mcp-config.json")
		if got := mcpsetup.OldEntries(system, folder); !slices.Equal(got, want) {
			t.Fatalf("%s: %q, not %q", system, got, want)
		}
		for _, other := range []string{hostedByURL, hostedByBridge, newEntry, `{}`, ``, `// not JSON`, `{"mcpServers": []}`, `{"mcpServers": {"nthcase": null}}`} {
			put(t, other, home, ".cursor", "mcp.json")
			if got := mcpsetup.OldEntries(system, folder); slices.Contains(got, want[1]) || len(got) != 2 {
				t.Errorf("%s: %s is taken for the old entry: %q", system, other, got)
			}
		}
		if got := mcpsetup.OldEntries(system, func(string) string { return "" }); len(got) != 0 {
			t.Errorf("%s, with no home folder: %q", system, got)
		}
	}
}

// The real program, in a home of its own: it says so in one line, changes nothing, and gives itself the new name.
func TestSetupTellsAPersonWhoHasTheOldEntry(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	setup := func() string {
		cmd := exec.Command(agent, "mcp", "setup")
		cmd.Env = environment(t, home, adbDir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}
	if said := setup(); strings.Contains(said, "old name") {
		t.Fatalf("a person who never had it is told of an old name:\n%s", said)
	}
	put(t, oldEntry, home, ".cursor", "mcp.json")
	path := "~/.cursor/mcp.json"
	if runtime.GOOS == "windows" {
		path = `%USERPROFILE%\.cursor\mcp.json`
	}
	want := "\nYou added this before, under its old name. Take the \"nthcase\" part out of " + path + ".\n"
	if said := setup(); strings.Count(said, want) != 1 || strings.Count(said, "old name") != 1 {
		t.Fatalf("it does not say %q once:\n%s", want, said)
	}
	if held, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json")); err != nil || string(held) != oldEntry {
		t.Fatalf("the AI tool's file was changed: %v\n%s", err, held)
	}

	a := startAITool(t, agent, adbDir)
	who, _ := json.Marshal(a.ask("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "Tester", "version": "1"}})["serverInfo"])
	a.leaves()
	if !bytes.Contains(who, []byte(`"name":"nthcase-phone"`)) {
		t.Fatalf("the server calls itself %s", who)
	}
}
