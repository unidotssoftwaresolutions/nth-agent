package localconn_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
)

// AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS: whose program it is can be found out with this system's own command, and
// without an administrator where the kernel named the account already.
func TestEachSystemsCommandNamesTheAccountBehindAPort(t *testing.T) {
	for _, c := range []struct {
		system string
		uid    int
		known  bool
		want   string
	}{
		{"darwin", 1002, true, "id -un 1002"},
		{"linux", 1002, true, "getent passwd 1002"},
		{"darwin", 0, false, "sudo lsof -nP -iTCP:5037 -sTCP:LISTEN"},
		{"linux", 0, true, "sudo lsof -nP -iTCP:5037 -sTCP:LISTEN"}, // root's socket can serve another account's program
		{"windows", 1002, true, `powershell -Command "Get-Process -IncludeUserName -Id (Get-NetTCPConnection -State Listen -LocalPort 5037).OwningProcess"`},
	} {
		if got := localconn.WhoseCommand(c.system, c.uid, c.known, 5037); got != c.want {
			t.Errorf("%s, uid %d (%v): %q, want %q", c.system, c.uid, c.known, got, c.want)
		}
	}
	if got := localconn.HoldsCommand("darwin", 21000, 21001); got != "lsof -nP -iTCP:21000,21001 -sTCP:LISTEN" {
		t.Errorf("two ports in one command: %q", got)
	}
}

// An Appium of one's own is never suggested on the port that is taken.
func TestAnAppiumOfOnesOwnIsOnAnotherPort(t *testing.T) {
	for _, taken := range []string{"http://127.0.0.1:4723", "http://127.0.0.1:4725", "http://localhost:4725/", ""} {
		own := localconn.OtherAppiumURL(taken)
		if localconn.PortOf(own) == localconn.PortOf(taken) || !strings.Contains(localconn.OwnAppiumCommand(own), "--address 127.0.0.1") {
			t.Errorf("%q is taken, and %q is suggested", taken, own)
		}
	}
	known := fmt.Errorf("get: %w", &localconn.NotThisAccount{Address: "127.0.0.1:4723", UID: 1002, Found: true})
	if says := localconn.WhoseAppium("http://127.0.0.1:4723", known); !strings.HasPrefix(says, "Another account on this computer") {
		t.Error(says)
	}
	if says := localconn.WhoseAppium("http://127.0.0.1:4723", &localconn.NotThisAccount{Address: "127.0.0.1:4723"}); !strings.Contains(says, "cannot tell") {
		t.Error(says)
	}
	if says := localconn.WhoseAppium("http://127.0.0.1:4723", errors.New("refused")); says != "" {
		t.Error(says)
	}
}
