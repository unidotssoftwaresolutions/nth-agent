package doctor

import (
	"context"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// ── AN_AGENT_WHOSE_TESTS_PASS_ON_WINDOWS: a made-up computer is asked for paths in its own spelling, on any host ─────
//
// WHAT HAPPENED: the doctor joined a made-up Mac's paths with filepath.Join, the HOST's. On windows-latest it asked the Mac
// for \sdk\platform-tools\adb, the Mac held no such file, and a ready computer was told to install Android Studio. Every run
// on a Mac or Linux was green, because there the two separators are the same.

// madeUp is, for each system, a computer whose variables are set, and one that has only what Android Studio installs.
func madeUp() map[string]computer {
	android := told(true, false)
	studioMac, studioWindows := "/home/ada/Library/Android/sdk/platform-tools/adb", `C:\Users\ada\AppData\Local\Android\Sdk\platform-tools\adb.exe`
	return map[string]computer{
		"darwin ready": ready,
		"linux ready": {system: "linux", has: "node npm appium adb", set: android,
			vars:  map[string]string{"ANDROID_HOME": "/sdk", "JAVA_HOME": "/jdk"},
			files: []string{"/sdk/platform-tools/adb", "/jdk/bin/java"}},
		"windows ready": {system: "windows", has: "node npm appium adb", set: android,
			vars:  map[string]string{"ANDROID_HOME": `C:\sdk`, "JAVA_HOME": `C:\jdk`},
			files: []string{`C:\sdk\platform-tools\adb.exe`, `C:\jdk\bin\java.exe`}},
		"darwin studio": {system: "darwin", has: "node npm appium", set: android,
			files: []string{studioMac, "/Applications/Android Studio.app/Contents/jbr/Contents/Home/bin/java"}},
		"linux studio": {system: "linux", has: "node npm appium javac", set: android,
			files: []string{"/home/ada/Android/Sdk/platform-tools/adb"}},
		"windows studio": {system: "windows", has: "node npm appium", set: android,
			vars:  map[string]string{"LOCALAPPDATA": `C:\Users\ada\AppData\Local`},
			files: []string{studioWindows, `C:\Program Files\Android\Android Studio\jbr\bin\java.exe`}},
	}
}

// separators is a system's own separator, then the other kind of host's.
func separators(system string) (own, other string) {
	if system == "windows" {
		return `\`, "/"
	}
	return "/", `\`
}

func titles(r Report) []string {
	var all []string
	for _, s := range r.Steps {
		all = append(all, s.Title)
	}
	return all
}

func TestAMadeUpComputerIsAskedInItsOwnSpelling(t *testing.T) {
	for name, m := range madeUp() {
		own, other := separators(m.system)
		want := []string(nil)
		if strings.HasSuffix(name, "studio") {
			want = []string{"Tell Appium where the Android tools are"}
		}

		// adb was found and lists no phone: computer.outcomes looks for adb on PATH alone, and half of these keep it in the SDK.
		outcomes := m.outcomes()
		outcomes[0] = inventory.Answered(inventory.Android, nil, nil)

		env, asked := m.env(), 0
		holds := env.SDK.IsFile
		env.SDK.IsFile = func(path string) bool {
			asked++
			if strings.Contains(path, other) {
				t.Errorf("%s: asked for %q, which is another system's spelling", name, path)
			}
			return holds(path)
		}
		if got := titles(Diagnose(context.Background(), env, outcomes)); !slices.Equal(got, want) {
			t.Errorf("%s: the steps are %q, want %q", name, got, want)
		}
		if asked < 2 {
			t.Errorf("instrument guard: %s was asked for %d files", name, asked)
		}

		// THE CONTROL, and the CI run itself: the same computer asked with the OTHER kind of host's join — a Mac and Linux
		// as Windows joins, Windows as Unix joins. It must look like a computer with no Android tools, on every host.
		env = m.env()
		env.SDK.IsFile = func(path string) bool { return holds(strings.ReplaceAll(path, own, other)) }
		if got := titles(Diagnose(context.Background(), env, outcomes)); !slices.Contains(got, "Install Android Studio") {
			t.Errorf("%s: asked with the other system's separator it must miss its files, or this test sees nothing; steps %q", name, got)
		}
	}
}

// A HOST'S JOIN IS NOT IN THE CODE THAT READS A MADE-UP COMPUTER. The test above cannot see one that only the host's own kind
// of computer reaches (a Mac's folder, joined on a Mac), so the import is refused: android.Where.Join is the one way.
func TestNoPathOfAMadeUpComputerIsJoinedByTheHost(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, filepath.Join("..", "android", "adbpath.go"))
	read := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		read++
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			if path, _ := strconv.Unquote(spec.Path.Value); path == "path/filepath" || path == "path" {
				t.Errorf("%s imports %q: join a computer's paths with android.Where.Join, which uses that computer's separator", name, path)
			}
		}
	}
	if read < 10 {
		t.Fatalf("instrument guard: %d files read", read)
	}
}
