//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// NO AI TOOL'S SETTINGS FILE IS OPENED BY `devices` OR `doctor`: one may hold the tokens of other servers, and a person does not expect
// another program to read it. Each file here is a named pipe, so whoever opens it is caught at it, whatever they do with what they read.

// settingsFiles is where the AI tools keep their servers and settings, in a person's home.
var settingsFiles = []string{
	".claude.json", ".claude/settings.json", ".claude/settings.local.json", ".codex/config.toml", ".cursor/mcp.json", ".copilot/mcp-config.json",
	"Library/Application Support/Claude/claude_desktop_config.json", ".config/Claude/claude_desktop_config.json",
	"Library/Application Support/Code/User/mcp.json", "Library/Application Support/Code/User/settings.json",
	".config/Code/User/mcp.json", ".config/Code/User/settings.json", ".gemini/settings.json", ".codeium/windsurf/mcp_config.json",
}

// opened is which settings files of home were opened while run ran. A pipe takes a writer only while somebody has it open to read, and
// its reader waits for one, so none is missed; the writer goes at once, and the reader reads an empty file.
func opened(t *testing.T, home string, run func()) []string {
	t.Helper()
	for _, file := range settingsFiles {
		path := filepath.Join(home, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil && !errors.Is(err, os.ErrExist) {
			t.Fatal(err)
		}
	}
	var seen []string
	done, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		for {
			for _, file := range settingsFiles {
				fd, err := syscall.Open(filepath.Join(home, filepath.FromSlash(file)), syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err != nil {
					continue
				}
				_ = syscall.Close(fd)
				if !slices.Contains(seen, file) {
					seen = append(seen, file)
				}
			}
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	run()
	close(done)
	<-watched
	return seen
}

func TestDevicesAndDoctorOpenNoAIToolsSettings(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	env := append(environment(t, home, adbDir), "PATH="+adbDir) // and no Appium, so a computer nobody chose anything on is for an AI tool alone
	typed := func(args ...string) []string {
		return opened(t, home, func() {
			cmd := exec.CommandContext(t.Context(), agent, args...)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError // doctor exits 1 where a run lacks something
			if err != nil && !errors.As(err, &exit) || !strings.Contains(string(out), "Android") && !strings.Contains(string(out), "phone or simulator") {
				t.Errorf("%v: %v\n%s", args, err, out)
			}
		})
	}
	// THE INSTRUMENT: mcp setup reads the files it names, to tell of an entry under the agent's old name, and is caught at each.
	if got := typed("mcp", "setup"); len(got) != 3 || !slices.Contains(got, ".cursor/mcp.json") || !slices.Contains(got, ".copilot/mcp-config.json") {
		t.Fatalf("instrument guard: mcp setup was seen to open %q", got)
	}
	var skip []string
	if runtime.GOOS == "darwin" {
		skip = []string{"--skip", "ios"} // no real iPhone is asked for
	}
	for _, args := range [][]string{{"devices"}, {"devices", "--json"}, {"doctor"}, {"doctor", "--why"}, {"doctor", "--json"}} {
		if got := typed(append(args, skip...)...); len(got) != 0 {
			t.Errorf("%v opened %q", args, got)
		}
	}
}

// The same of the one question that asks about AI tools, on a computer nothing shows is for runs: --skip is a choice, and ends it sooner.
func TestWhetherAnAIToolMayInstallIsNotReadFromItsSettings(t *testing.T) {
	home := aHomeOfItsOwn(t)
	if got := opened(t, home, func() {
		if said := devicesScreen(t, bare()); strings.Contains(said, installNote) {
			t.Errorf("no session was kept, and the note is shown:\n%s", said)
		}
	}); len(got) != 0 {
		t.Errorf("opened %q", got)
	}
}
