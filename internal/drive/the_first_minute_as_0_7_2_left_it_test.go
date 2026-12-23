package drive

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// A PERSON WHO NEVER SAVES A TEST SEES WHAT 0.7.2 SHOWED. The files under testdata/as-0.7.2 were written by 0.7.2 itself: this file was put in
// its tree and run there with -update. Do not write them from a later tree. What `doctor` and `devices` print has golden files of its own.
var update = flag.Bool("update", false, "write what this tree says as what 0.7.2 said; only for 0.7.2's own tree")

func as072(t *testing.T, name, got string) string {
	t.Helper()
	path := filepath.Join("testdata", "as-0.7.2", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(want)
}

// listOf is the server's whole answer to tools/list, as it goes to the AI tool, after its answer to initialize.
func listOf(t *testing.T, d *Desk) string {
	t.Helper()
	server := &mcp.Server{Name: mcpsetup.Name, Title: "t", Version: "0", Instructions: Instructions, Tools: d.Tools()}
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}` + "\n" + `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	var out bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// The list is 0.7.2's with two tools more, test_steps and save_test, and one that only looks has neither.
func TestTheToolListGainsTwoToolsAndNothingToLook(t *testing.T) {
	for name, d := range map[string]*Desk{"list": {}, "list-read-only": {ReadOnly: true}, "list-app-changes": {AppChanges: true}} {
		got := withoutWhoseWords(t, listOf(t, d))
		want := as072(t, name+".json", got)
		if !d.ReadOnly && !*update {
			from := strings.Index(got, `{"annotations":{"destructiveHint":false,"openWorldHint":false,"readOnlyHint":true},"description":"The steps save_test`)
			end := `"title":"Save the steps as a test"}`
			to := from + strings.Index(got[max(from, 0):], end) + len(end)
			if from < 1 || to <= from {
				t.Fatalf("%s: the two are not in it: %s", name, got)
			}
			two := got[from:to]
			if strings.Count(two, `"annotations"`) != 2 || strings.Count(two, `"openWorldHint":true`) != 1 || strings.Count(got, `"openWorldHint":true`) != 1 {
				t.Errorf("%s: save_test alone reaches out of this computer: %s", name, two)
			}
			got = got[:from-1] + got[to:] // with the comma before them
		}
		if got != want {
			t.Errorf("%s is not what 0.7.2 listed:\n%s\nwant\n%s", name, got, want)
		}
	}
}

func TestSetupSaysWhat072Said(t *testing.T) {
	served := []string{"npx", "-y", "nthcase-agent@latest", "mcp"}
	var b strings.Builder
	for _, system := range []string{"darwin", "linux", "windows"} {
		b.WriteString(mcpsetup.Text(system, served, nil, "", ui.Mode{}) + "\n────\n")
		b.WriteString(mcpsetup.Text(system, append(served[:4:4], "--read-only", "--device", fakephone.Serial), []string{"~/.cursor/mcp.json"}, "Get adb first.", ui.Mode{}) + "\n────\n")
	}
	// One line is new: how to undo what save_test does, for a person who uses it.
	const unlink = "To unlink it from NthCase:     npx nthcase-agent@latest mcp unlink\n"
	if n := strings.Count(b.String(), unlink); n != 6 && !*update {
		t.Errorf("mcp unlink is named %d times", n)
	}
	if got, want := strings.ReplaceAll(b.String(), unlink, ""), withGrokBuild(as072(t, "setup.txt", b.String())); got != want {
		t.Errorf("mcp setup is not what 0.7.2 said:\n%s", b.String())
	}
}

// Every tool 0.7.2 had, asked the same things of the same phone, says the same.
func TestEveryToolOf072AnswersAsItDid(t *testing.T) { inThePhonesTime(t, everyToolOf072AnswersAsItDid) }

func everyToolOf072AnswersAsItDid(t *testing.T) {
	p := fakephone.New()
	d, _ := desk(t, p)
	d.AppChanges = true
	var b strings.Builder
	say := func(name string, args map[string]any) string {
		a := call(t, d, name, args)
		fmt.Fprintf(&b, "%s %s failed=%v\n%s\n\n", name, asJSON(t, args), a.Failed, words(a))
		return words(a)
	}
	say("devices", nil)
	say("apps", nil)
	say("apps", map[string]any{"find": "settings"})
	say("screen", nil)
	list := say("elements", nil)
	say("type", map[string]any{"id": idOf(t, list, "Email"), "text": "ada@example.com", "clear": true, "step": "the address"})
	list = say("elements", nil)
	say("type", map[string]any{"id": idOf(t, list, "password field"), "text": "correct horse", "enter": true, "show_elements": true})
	list = say("elements", map[string]any{"find": "Reset"})
	say("tap", map[string]any{"id": idOf(t, list, `"Reset"`)})
	say("tap", map[string]any{"id": "a1"})
	say("long_press", map[string]any{"x": 418.0, "y": 182.0})
	say("scroll", map[string]any{"direction": "down"})
	say("scroll", map[string]any{"direction": "sideways"})
	say("press", map[string]any{"key": "home"})
	say("press", map[string]any{"key": "wake"})
	say("open_app", map[string]any{"app": fakephone.Settings})
	say("open_app", map[string]any{"app": "com.example.absent"})
	list = say("elements", nil)
	say("tap", map[string]any{"id": idOf(t, list, `"Accessibility"`)})
	say("stop_app", map[string]any{"app": fakephone.Shop})
	say("logs", map[string]any{"app": fakephone.Shop})
	say("clear_data", map[string]any{"app": fakephone.Shop})
	say("uninstall", map[string]any{"app": fakephone.Shop})
	say("install", map[string]any{"path": "app.apk"})
	if want := withOurIDs("answers.txt", as072(t, "answers.txt", b.String())); b.String() != want { // AMENDED: the phone's id is one of ours
		t.Errorf("a tool answers otherwise than in 0.7.2:\n%s\nwant\n%s", b.String(), want)
	}
}
