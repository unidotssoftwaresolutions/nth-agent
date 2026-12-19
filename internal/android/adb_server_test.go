package android_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/netcap"
)

// A_MACHINE_THAT_STAYS_THE_CUSTOMERS — adb's server decides which phones this machine has, so the agent uses adb
// only through a server this account runs on this machine.
//
// Every case here points adb at a port THIS TEST holds (ANDROID_ADB_SERVER_PORT) and puts a stub `adb` on PATH that
// leaves a mark when it runs: no real adb runs and no real adb server is contacted.

const cabledListing = "List of devices attached\nR5CT64M346B device usb:2-1.1 product:m34x model:SM_M346B1 device:m34x transport_id:1\n"

// adbStub puts an `adb` on PATH that prints the listing and leaves a mark, and returns where the mark goes.
func adbStub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mark := filepath.Join(dir, "ran")
	script := "#!/bin/sh\ntouch " + shellQuote(mark) + "\nprintf '%s' " + shellQuote(cabledListing) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ADB_SERVER_SOCKET", "")
	t.Setenv("ANDROID_ADB_SERVER_ADDRESS", "")
	return mark
}

// adbServerHeldByThisTest opens a listener and points adb at it.
func adbServerHeldByThisTest(t *testing.T) {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	t.Setenv("ANDROID_ADB_SERVER_PORT", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))
}

func ran(mark string) bool { _, err := os.Stat(mark); return err == nil }

func anotherAccount(net.Conn) (int, bool) { return 1002, true }

func TestAnAdbServerAnotherAccountRunsIsNeverAsked(t *testing.T) {
	mark := adbStub(t)
	adbServerHeldByThisTest(t)

	outcome := android.Probe{Run: android.NewAdbRunner(anotherAccount), Enabled: true}.Outcome(context.Background())
	if !outcome.IsCouldNotAsk() {
		t.Fatalf("a machine whose adb server another account runs could not be asked about its phones, got %s with %v",
			outcome.KindString(), outcome.Offerable())
	}
	if ran(mark) {
		t.Fatal("adb was run against a server another account runs")
	}
	// AMENDED (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS): what is happening first, then the facts. WAS: "runs as another account on this
	// machine (uid 1002), so the agent will not use it as adb's server".
	if want := "another account on this computer is using its Android phones (adb's server on 127.0.0.1:"; !strings.HasPrefix(outcome.Reason(), want) || !strings.Contains(outcome.Reason(), "runs as uid 1002") {
		t.Fatalf("the reason says why in plain words (%q), got %q", want, outcome.Reason())
	}
	// WAS: "adb start-server", after advice that began with stopping that account's server.
	if !strings.HasPrefix(outcome.Remedy(), "First see which account it is") || !strings.Contains(outcome.Remedy(), "ask them") {
		t.Fatalf("the remedy begins with whose it is, got %q", outcome.Remedy())
	}
}

func TestThisAccountsOwnAdbServerIsUsed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake adb here is a #!/bin/sh script, which Windows cannot run; the ubuntu and macOS runs hold this, and the adb search on Windows is held by an_agent_that_drives_android_on_any_machine_test.go")
	}
	mark := adbStub(t)
	adbServerHeldByThisTest(t)

	outcome := android.Probe{Run: android.NewAdbRunner(nil), Enabled: true}.Outcome(context.Background())
	if !outcome.IsAnswered() || len(outcome.Offerable()) != 1 || !ran(mark) {
		t.Fatalf("this account's own server, asked of the real kernel, is used: %s %v (ran %v) %q",
			outcome.KindString(), outcome.Offerable(), ran(mark), outcome.Reason())
	}
}

// NOTHING LISTENING is the ordinary first run: adb starts its own server, as this account.
//
// AMENDED (ANOTHER_ACCOUNT_AND_LIMITS): the stub stands for an adb that starts its server, so once it has run, the
// kernel's table shows a server of this account's on the port (ServerGuard.Listeners); an answer with no server of this
// account's listening afterwards is not used. WAS: NewAdbRunner(anotherAccount), with nothing listening before or
// after.
func TestNoAdbServerYetIsNotARefusal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake adb here is a #!/bin/sh script, which Windows cannot run; the ubuntu and macOS runs hold this, and the adb search on Windows is held by an_agent_that_drives_android_on_any_machine_test.go")
	}
	mark := adbStub(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	t.Setenv("ANDROID_ADB_SERVER_PORT", strconv.Itoa(port))

	started := func(int) ([]netcap.Listener, bool) {
		if !ran(mark) {
			return nil, true
		}
		return []netcap.Listener{{IP: net.IPv4(127, 0, 0, 1), UID: netcap.ThisAccount(), Known: true}}, true
	}
	guard := android.ServerGuard{Owner: anotherAccount, Listeners: started}
	outcome := android.Probe{Run: android.NewGuardedAdbRunner(guard), Enabled: true}.Outcome(context.Background())
	if !outcome.IsAnswered() || !ran(mark) {
		t.Fatalf("with no server listening adb starts this account's own: %s %q", outcome.KindString(), outcome.Reason())
	}
}

// AN adb THAT IS STOPPED because its caller's time was up says that, and not "signal: killed", which is all adb itself leaves behind. The
// caller tells a phone that is slow from one that refused by it (internal/drive).
func TestAnAdbStoppedInTheMiddleSaysWhoseTimeWasUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake adb here is a #!/bin/sh script")
	}
	mark := adbStub(t)
	script := "#!/bin/sh\ntouch " + shellQuote(mark) + "\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(mark), "adb"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	adbServerHeldByThisTest(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		for !ran(mark) { // stopped once it runs, however long that takes here
			time.Sleep(time.Millisecond)
		}
		stop()
	}()
	if _, err := android.Ask(ctx, android.Question{Args: []string{"-s", "X", "shell", "true"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("it says %v", err)
	}
}

// A SERVER ELSEWHERE cannot be checked, so it is not used — and nothing is dialled to find that out.
func TestAnAdbServerOffThisMachineIsNotUsed(t *testing.T) {
	for _, c := range []struct{ name, value string }{
		{"ADB_SERVER_SOCKET", "tcp:192.0.2.1:5037"},
		{"ADB_SERVER_SOCKET", "localfilesystem:/tmp/adb.sock"},
		{"ANDROID_ADB_SERVER_ADDRESS", "192.0.2.1"},
	} {
		t.Run(c.name+"="+c.value, func(t *testing.T) {
			mark := adbStub(t)
			t.Setenv(c.name, c.value)
			outcome := android.Probe{Run: android.NewAdbRunner(nil), Enabled: true}.Outcome(context.Background())
			if !outcome.IsCouldNotAsk() || ran(mark) {
				t.Fatalf("an adb server off this machine is not used: %s (ran %v)", outcome.KindString(), ran(mark))
			}
			if !strings.Contains(outcome.Reason(), c.name) {
				t.Fatalf("the reason names the variable that points adb elsewhere, got %q", outcome.Reason())
			}
		})
	}
}
