package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcpsetup"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/ui"
)

// THE_FIRST_MINUTE_ON_A_BARE_COMPUTER, in the real program: no adb on PATH and none in this home, so each surface says the install step
// itself; then adb is put where that step puts it, and the same server, never restarted, uses the phone.
func TestAdbInstalledWhileTheAIToolIsOpenIsFoundWithoutARestart(t *testing.T) {
	agent, adbDir := built(t)
	home := t.TempDir()
	here := android.ThisMachine()
	here.Home = home
	here.Getenv = func(name string) string {
		if name == "LOCALAPPDATA" {
			return filepath.Join(home, "local")
		}
		return ""
	}
	nothing := t.TempDir()
	here.LookPath = func(name string) (string, error) {
		if filepath.IsAbs(name) {
			return exec.LookPath(name)
		}
		return "", exec.ErrNotFound
	}
	if android.HasAdb(here) {
		t.Skip("this computer has an adb in a folder the agent looks in without PATH (Homebrew's), so it cannot stand for a bare one")
	}
	env := append(environment(t, home, adbDir), "PATH="+nothing) // the last of a name is the one a program gets
	step := android.InstallAdb(here).Sentence()

	a := startAIToolIn(t, agent, home, env)
	a.begin()
	for _, tool := range []string{"screen", "devices"} {
		if said, failed := a.call(tool, nil); !failed || said != android.NoAdbHere(here) {
			t.Fatalf("%s: %s", tool, said)
		}
	}
	for _, typed := range [][]string{{"devices", "--skip", "ios"}, {"mcp", "setup"}} {
		cmd := exec.Command(agent, typed...)
		cmd.Env = env
		out, _ := cmd.Output() // devices exits 1: nothing could be asked
		if said := strings.Join(strings.Fields(string(out)), " "); strings.Count(said, step) != 1 {
			t.Errorf("%v does not say the step once:\n%s", typed, out)
		}
	}

	adb := "adb"
	if runtime.GOOS == "windows" {
		adb = "adb.exe"
	}
	program, err := os.ReadFile(filepath.Join(adbDir, adb))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "platform-tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "platform-tools", adb), program, 0o755); err != nil {
		t.Fatal(err)
	}
	if said, failed := a.call("devices", nil); failed || !strings.Contains(said, fakephone.Serial+": Pixel 8, Android 16, 1080x2400, ready") {
		t.Fatalf("adb is here now, and the same server says: %s", said)
	}
	a.leaves()
}

// `mcp setup` says the step before any AI tool's, and nothing new when adb is here.
func TestSetupSaysHowToGetAdbFirst(t *testing.T) {
	served := []string{"npx", "-y", "nthcase-agent@latest", "mcp"}
	const first = "adb is not here. To install it, do this."
	with, without := mcpsetup.Text("linux", served, nil, first, ui.Mode{}), mcpsetup.Text("linux", served, nil, "", ui.Mode{})
	if at := strings.Index(with, first); at < 0 || at > strings.Index(with, "Claude Code") {
		t.Fatalf("it does not come first:\n%s", with)
	}
	if strings.Contains(without, "adb") || strings.Replace(with, "\n"+first+"\n\n", "", 1) != without {
		t.Fatalf("with adb here, it says something else:\n%s", without)
	}
}
