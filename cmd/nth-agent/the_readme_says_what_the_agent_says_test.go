package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/command"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/simulator"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// THE README SAYS WHAT THE AGENT SAYS. Where the README's AI-tool part quotes the agent, a person reads the page and then meets
// the agent's own words, and the two must be one text: a command copied from the page has to be the command the agent gives. And
// where the page names a tool, a key or an argument, the AI tool has to have it. Each is read from the code, never typed here.

// readmeCustomerHalf is the README as a customer reads it, on npm too: everything above the boundary.
func readmeCustomerHalf(t *testing.T) string {
	t.Helper()
	customer, _, found := strings.Cut(readmeText(t), readmeBoundary)
	if !found {
		t.Fatalf("instrument guard: the README has no %s boundary", readmeBoundary)
	}
	return customer
}

// plain is a text with its Markdown marks and its line breaks gone, so a sentence is found however the page wraps or marks it.
func plain(text string) string {
	return fold(strings.NewReplacer("`", "", "*", "", "\n", " ").Replace(text))
}

func TestTheReadmeQuotesTheAgentsOwnWords(t *testing.T) {
	customer := readmeCustomerHalf(t)
	changelog := changelogText(t)

	// The command that opens a simulator, as the AI tool is given it when none is open: whole, in its backticks, on both.
	_, open, _ := strings.Cut(simhelper.ErrNoneOpen.Error(), "`")
	open, _, found := strings.Cut(open, "`")
	if !found || !strings.HasPrefix(open, "open -a ") {
		t.Fatalf("instrument guard: no command read out of %q", simhelper.ErrNoneOpen.Error())
	}
	if !strings.Contains(customer, "`"+open+"`") {
		t.Errorf("the README does not give the command the agent gives to open a simulator, character for character: `%s`", open)
	}

	// What a test saved from a simulator needs, as the agent says it once after the first save.
	saved := (&simulator.Driver{}).Words("").Saved
	const build = "upload the .app folder Xcode built, zipped"
	if !strings.Contains(saved, build) {
		t.Fatalf("instrument guard: the agent no longer says %q after a save: %q", build, saved)
	}
	for name, page := range map[string]string{"the README": customer, "the CHANGELOG": changelog} {
		if !strings.Contains(plain(page), build) {
			t.Errorf("%s does not say what the agent says a saved test needs: %q", name, build)
		}
	}

	// The question to ask first, as mcp setup says it.
	ask := `"What is on my phone's screen?"`
	if !strings.Contains(mcpsetup.Text("darwin", []string{"npx", "mcp"}, nil, "", ui.Mode{}), ask) {
		t.Fatalf("instrument guard: mcp setup no longer says %s", ask)
	}
	if !strings.Contains(customer, "*"+ask+"*") {
		t.Errorf("the README does not give the question mcp setup gives: %s", ask)
	}

	// The line that adds this server to Claude Code, as mcp setup gives it. It is the first command on the page.
	served := command.Served("", true, "mcp")
	add := ""
	for _, line := range strings.Split(mcpsetup.Text("darwin", served, nil, "", ui.Mode{}), "\n") {
		if strings.HasPrefix(line, "  claude mcp add ") {
			add = strings.TrimSpace(line)
		}
	}
	if !strings.HasSuffix(add, strings.Join(served, " ")) {
		t.Fatalf("instrument guard: no line for Claude Code read out of mcp setup: %q", add)
	}
	_, first, _ := strings.Cut(customer, "\n```\n")
	first, _, _ = strings.Cut(first, "\n```")
	if want := strings.ReplaceAll(add, command.Package, "{{PACKAGE}}"); first != want {
		t.Errorf("the README's first command is %q, and mcp setup gives Claude Code %q", first, want)
	}

	// Grok Build was called Cursor: the page says so once, in mcp setup's words, and then uses the new name alone.
	const renamed = "Grok Build (formerly Cursor)"
	if !strings.Contains(mcpsetup.Text("darwin", served, nil, "", ui.Mode{}), "\n"+renamed+" — put this in ~/.cursor/mcp.json:") {
		t.Fatalf("instrument guard: mcp setup no longer names %s and its file", renamed)
	}
	if before, _, _ := strings.Cut(customer, renamed); strings.Contains(before, "Grok Build") || strings.Count(customer, "Cursor") != 1 || before == customer {
		t.Errorf("the README does not name the tool %q first and Grok Build after that", renamed)
	}

	// A real iPhone, as the AI tool is told of one.
	ofAnIPhone := (&simulator.Driver{}).Words(simulator.IDOf("00008110-0000C0FFEE0000B2")).Saved
	const ipa = ".ipa file"
	if !strings.Contains(ofAnIPhone, ipa) {
		t.Fatalf("instrument guard: the agent no longer asks for an %s after a save from an iPhone: %q", ipa, ofAnIPhone)
	}
	for name, page := range map[string]string{"the README": customer, "the CHANGELOG": changelog} {
		if !strings.Contains(plain(page), ipa) || strings.Contains(page, "cannot use a real iPhone yet") {
			t.Errorf("%s does not say what is true of a real iPhone", name)
		}
	}
}

func TestTheReadmeNamesTheToolsTheAgentHas(t *testing.T) {
	// Every tool there is: both platforms offered, and app changes allowed.
	desk := &drive.Desk{Also: []drive.Driver{&simulator.Driver{}}, AppChanges: true}
	schemas := map[string]json.RawMessage{}
	for _, tool := range desk.Tools() {
		schemas[tool.Name] = tool.Input
	}
	if len(schemas) < 17 {
		t.Fatalf("instrument guard: %d tools read", len(schemas))
	}

	section := readmeSection(t, "## Every option, in full")
	_, section, found := strings.Cut(section, "### `mcp`, its options and tools\n")
	if !found {
		t.Fatal("the README has no `mcp`, its options and tools part")
	}
	section, _, _ = strings.Cut(section, "\n### ")
	text := plain(section)

	// The tools it lists are tools, and each tool there is is named.
	_, list, found := strings.Cut(section, "**Its tools:**")
	list, _, _ = strings.Cut(list, "\n\n")
	if !found {
		t.Fatal("the README's mcp part has no **Its tools:** paragraph")
	}
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(list, -1) {
		if _, ok := schemas[m[1]]; !ok {
			t.Errorf("the README lists the tool %q, and the AI tool has none of that name", m[1])
		}
	}
	for name := range schemas {
		if !strings.Contains(section, "`"+name+"`") && !regexp.MustCompile(`\b`+name+`\b`).MatchString(text) {
			t.Errorf("the AI tool has %q, and the README's mcp part does not name it", name)
		}
	}

	// press, with the keys it takes.
	var press struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemas["press"], &press); err != nil {
		t.Fatal(err)
	}
	keys := press.Properties["key"].Enum
	if len(keys) == 0 || !strings.Contains(list, "`press` ("+strings.Join(keys[:len(keys)-1], ", ")+" and "+keys[len(keys)-1]+")") &&
		!strings.Contains(list, "`press` ("+strings.Join(keys, ", ")+")") {
		t.Errorf("the README's press does not list the keys it takes: %v", keys)
	}

	// devices, with platform: ios.
	var devices struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schemas["devices"], &devices); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(devices.Properties["platform"].Enum, "ios") {
		t.Fatalf("instrument guard: devices takes no platform ios: %s", schemas["devices"])
	}
	if !strings.Contains(section, "`devices` takes `platform: ios`") {
		t.Error("the README does not say that devices takes platform: ios")
	}
}

// The help's line for mcp and the README's are one sentence, so they cannot again say two things about which devices it uses.
func TestTheHelpAndTheReadmeSayOneThingOfMcp(t *testing.T) {
	var line string
	for _, l := range strings.Split(usageTemplate, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "mcp" {
			line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "mcp"))
		}
	}
	says, _, found := strings.Cut(line, ": mcp setup")
	if !found {
		t.Fatalf("instrument guard: no mcp line read out of the help: %q", line)
	}
	if !strings.Contains(readmeCustomerHalf(t), "npx {{PACKAGE}}@latest mcp          # "+says+" (") {
		t.Errorf("the README's command list does not say of mcp what the help says: %q", says)
	}
}

// readmeCommands is every command of this agent the README shows a customer, as a person would type it: in a fenced block up to the
// prose beside it (two spaces, or a #), and in a line of text up to its closing backtick, quote or punctuation. A line that ends in a
// backslash goes on in the next. A value in double quotes is one word. A part in brackets is optional, and an ellipsis stands for what
// another part says: both are left out. A command of one word is the name of a verb, which the verb census holds.
func readmeCommands(text string) [][]string {
	const lead = "npx {{PACKAGE}}@latest "
	text = regexp.MustCompile(`\\\n\s*`).ReplaceAllString(text, "")
	word := regexp.MustCompile(`"[^"]*"|[^\s"]+`)
	var commands [][]string
	for _, line := range strings.Split(text, "\n") {
		for rest := line; ; {
			at := strings.Index(rest, lead)
			if at < 0 {
				break
			}
			rest = rest[at+len(lead):]
			end := len(rest)
			for _, stop := range []string{"`", "'", "  ", " #", ", ", "; ", ")", "*"} {
				if i := strings.Index(rest, stop); i >= 0 && i < end {
					end = i
				}
			}
			var words []string
			for _, w := range word.FindAllString(rest[:end], -1) {
				if strings.HasPrefix(w, "[") {
					break
				}
				if w = strings.TrimRight(w, ".:"); w != "…" && w != "" {
					words = append(words, strings.Trim(w, `"`))
				}
			}
			if len(words) > 1 {
				commands = append(commands, words)
			}
		}
	}
	return commands
}

// Every command the README shows is one the agent has, with the words and options it takes: each is read as the agent reads it.
func TestEveryCommandTheReadmeShowsIsOneTheAgentTakes(t *testing.T) {
	commands := readmeCommands(readmeCustomerHalf(t))
	if len(commands) < 20 {
		t.Fatalf("instrument guard: %d commands read out of the README", len(commands))
	}
	for _, words := range commands {
		var out, errOut strings.Builder
		if inv, code := parse(words, verbs, &out, &errOut); inv == nil && code != exitOK {
			t.Errorf("the README shows `%s`, and the agent refuses it:\n%s", strings.Join(words, " "), errOut.String())
		}
	}
	t.Logf("%d commands read, each taken: %q", len(commands), commands)
	// THE WALK CAN SAY NO: a command the agent has not got is refused here too.
	for _, planted := range []string{"`npx {{PACKAGE}}@latest mcp start`", "npx {{PACKAGE}}@latest devices --platform ios   prose"} {
		words := readmeCommands(planted)[0]
		var out, errOut strings.Builder
		if inv, _ := parse(words, verbs, &out, &errOut); inv != nil {
			t.Errorf("instrument guard: a planted %q was taken", planted)
		}
	}
}
