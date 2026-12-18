package android_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
)

// A PATH IS JOINED AS THE COMPUTER IT IS ON JOINS IT, whatever system runs the test (AN_AGENT_WHOSE_TESTS_PASS_ON_WINDOWS).
func TestAPathIsJoinedByTheSystemItIsOn(t *testing.T) {
	for _, c := range []struct {
		system string
		parts  []string
		want   string
	}{
		{"darwin", []string{"/sdk", "platform-tools", "adb"}, "/sdk/platform-tools/adb"},
		{"linux", []string{"/home/ada/", "Android", "Sdk"}, "/home/ada/Android/Sdk"},
		{"linux", []string{"platform-tools", "adb"}, "platform-tools/adb"},
		{"windows", []string{`C:\sdk`, "platform-tools", "adb.exe"}, `C:\sdk\platform-tools\adb.exe`},
		{"windows", []string{`C:\sdk\`, "platform-tools", "adb.exe"}, `C:\sdk\platform-tools\adb.exe`},
		{"windows", []string{"C:/sdk", "platform-tools", "adb.exe"}, `C:\sdk\platform-tools\adb.exe`},
		{"windows", []string{`C:\Program Files\Android\Android Studio\jbr`, "bin", "java.exe"}, `C:\Program Files\Android\Android Studio\jbr\bin\java.exe`},
		{"windows", []string{"platform-tools", "adb.exe"}, `platform-tools\adb.exe`},
	} {
		if got := (android.Where{System: c.system}).Join(c.parts...); got != c.want {
			t.Errorf("%s joins %q as %q, want %q", c.system, c.parts, got, c.want)
		}
	}
}

// …and a real computer is read exactly as before: there it is filepath.Join, for a share and a dotted path too.
func TestOnTheRealComputerItIsFilepathJoin(t *testing.T) {
	here := android.Where{System: runtime.GOOS}
	for _, folder := range []string{"/sdk", `C:\sdk`, `C:/sdk/`, "C:", `\\server\share\sdk`, "/a/../sdk//x/.", "sdk", ""} {
		if got, want := here.Join(folder, "platform-tools", "adb"), filepath.Join(folder, "platform-tools", "adb"); got != want {
			t.Errorf("%q: joined as %q, filepath.Join says %q", folder, got, want)
		}
	}
}
