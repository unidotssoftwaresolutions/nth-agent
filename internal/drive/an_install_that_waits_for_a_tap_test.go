package drive

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/mcp"
)

// ONE_LINE_ABOUT_INSTALLS: a phone that asks the person before it installs an app. The AI tool is told what to say to them while there is
// still time to tap, and asking again never installs the file a second time.

const asksFirst = "app.apk is not installed on Pixel 8 yet, and the phone may be asking: look at the phone's screen, and tap to allow the install. Then ask again."

func apkFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// asking is a desk that may install, and a phone that asks first.
func asking(t *testing.T) (*Desk, *fakephone.Phone) {
	p := fakephone.New()
	p.Asks = true
	d, _ := desk(t, p)
	d.AppChanges = true
	return d, p
}

func taps(p *fakephone.Phone) { p.Be(func() { p.Asks = false }) }

// installed is how often the phone asked, and how often an app was put on it.
func installed(p *fakephone.Phone) (asked, done int) {
	for _, line := range ran(p) {
		if strings.Contains(line, " install -r ") {
			done++
		}
	}
	p.Be(func() { asked = p.Asked })
	return asked, done
}

func wantInstalls(t *testing.T, p *fakephone.Phone, asked, done int) {
	t.Helper()
	if a, n := installed(p); a != asked || n != done {
		t.Fatalf("the phone asked %d times and installed %d times, want %d and %d", a, n, asked, done)
	}
}

func TestAnInstallThatWaitsForATapSaysSoAndGoesOn(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		apk := map[string]any{"path": apkFile(t, "app.apk")}
		for range 2 { // asked again before anybody tapped: the same install, and the same words
			began := time.Now()
			if said := refuses(t, d, "install", apk); said != asksFirst {
				t.Fatal(said)
			}
			if took := time.Since(began); took < AnswerWithin || took > AnswerWithin+stillThereWithin {
				t.Fatalf("it answered after %s", took)
			}
		}
		works(t, d, "devices", nil) // the desk is free while the phone asks
		wantInstalls(t, p, 1, 0)
		taps(p)
		time.Sleep(2 * letGoAfter) // the person comes back later, and the phone was given back meanwhile
		d.mu.Lock()
		held := len(d.phones)
		d.mu.Unlock()
		if held != 0 {
			t.Fatal("the phone is still held")
		}
		works(t, d, "install", apk, "Installed app.apk on Pixel 8.")
		wantInstalls(t, p, 1, 1)
		works(t, d, "install", apk, "Installed app.apk on Pixel 8.") // told once; asked for after that, it is a new install
		wantInstalls(t, p, 1, 2)
	})
}

func TestATapWhileTheCallWaitsIsEnough(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		time.AfterFunc(20*time.Second, func() { taps(p) })
		works(t, d, "install", map[string]any{"path": apkFile(t, "app.apk")}, "Installed app.apk on Pixel 8.")
		wantInstalls(t, p, 1, 1)
	})
}

// The install ends at the limit it always had, and asking then says so: it does not begin another by itself.
func TestAnInstallNobodyAllowsEndsAtItsLimit(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		apk := map[string]any{"path": apkFile(t, "app.apk")}
		refuses(t, d, "install", apk, asksFirst)
		in := d.installs[0]
		time.Sleep(installWithin - AnswerWithin - 10*time.Second)
		if !in.running() {
			t.Fatal("it ended early")
		}
		time.Sleep(20 * time.Second)
		if in.running() {
			t.Fatal("it waits past its limit")
		}
		refuses(t, d, "install", apk, "app.apk was not installed on Pixel 8 in 5 minutes", "tap to allow the install", "install it again only if it is not there")
		wantInstalls(t, p, 1, 0)
		refuses(t, d, "install", apk, asksFirst)
		wantInstalls(t, p, 2, 0)
	})
}

func TestAnotherFileWaitsForTheOneThePhoneAsksAbout(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		first, other := map[string]any{"path": apkFile(t, "app.apk")}, map[string]any{"path": apkFile(t, "other.apk")}
		refuses(t, d, "install", first, asksFirst)
		refuses(t, d, "install", other, asksFirst)
		wantInstalls(t, p, 1, 0)
		taps(p)
		time.Sleep(time.Second) // the phone installs the first one
		works(t, d, "install", other, "Installed other.apk on Pixel 8.")
		works(t, d, "install", first, "Installed app.apk on Pixel 8.")
		wantInstalls(t, p, 1, 2)
	})
}

// A file built again, and an app taken off since, are each a new install.
func TestWhatEndedUntoldIsNotSaidOfAnotherInstall(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		d, p := asking(t)
		apk := map[string]any{"path": apkFile(t, "app.apk")}
		refuses(t, d, "install", apk, asksFirst)
		taps(p)
		time.Sleep(time.Second)
		if err := os.WriteFile(apk["path"].(string), []byte("built again"), 0o600); err != nil {
			t.Fatal(err)
		}
		works(t, d, "install", apk, "Installed app.apk")
		wantInstalls(t, p, 1, 2)

		p.Be(func() { p.Asks = true })
		refuses(t, d, "install", apk, asksFirst)
		taps(p)
		time.Sleep(time.Second)
		works(t, d, "uninstall", map[string]any{"app": fakephone.Shop})
		works(t, d, "install", apk, "Installed app.apk")
		wantInstalls(t, p, 2, 4)
	})
}

// Nothing is left running when the phone goes, when the AI tool takes the call back, or when it leaves.
func TestAnInstallEndsWithWhatItWasFor(t *testing.T) {
	inThePhonesTime(t, func(t *testing.T) {
		apk := map[string]any{"path": apkFile(t, "app.apk")}
		d, p := asking(t)
		time.AfterFunc(10*time.Second, func() { p.Be(func() { p.Gone = true }) })
		refuses(t, d, "install", apk, "Pixel 8 is no longer attached.")
		if len(d.installs) != 0 {
			t.Fatal("an install goes on, on a phone that is gone")
		}

		d, p = asking(t)
		var install mcp.Tool
		for _, tool := range d.Tools() {
			if tool.Name == "install" {
				install = tool
			}
		}
		ctx, back := context.WithTimeout(t.Context(), 10*time.Second)
		defer back()
		install.Call(ctx, apk)
		if len(d.installs) != 0 {
			t.Fatal("an install goes on after its call was taken back")
		}

		refuses(t, d, "install", apk, asksFirst)
		in := d.installs[0]
		d.LetGo()
		if in.running() {
			t.Fatal("an install goes on after the AI tool left")
		}
		wantInstalls(t, p, 2, 0)
	})
}
