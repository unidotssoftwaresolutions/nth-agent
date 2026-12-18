package android

import (
	"errors"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/localconn"
)

// inOrder says whether parts stand in text, each after the one before.
func inOrder(text string, parts ...string) bool {
	last := -1
	for _, part := range parts {
		at := strings.Index(text, part)
		if at <= last {
			return false
		}
		last = at
	}
	return true
}

// AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS: advice about a program another account runs never begins with stopping it,
// and says what stopping it costs before the command that does.
func TestAnotherAccountsAdbIsStoppedLastAndItsCostIsSaidFirst(t *testing.T) {
	order := []string{"First see which account it is", "If it is yours", "stop it there", "somebody else's, ask them", "only as a last step", WhatThatEnds, StopTheirServer}
	for _, system := range []string{"darwin", "linux", "windows"} {
		for _, err := range []error{
			&localconn.NotThisAccount{What: "adb's server", Address: "127.0.0.1:5037", UID: 1002, Found: true},
			&localconn.NotThisAccount{What: "adb's server", Address: "127.0.0.1:5037"},
		} {
			_, remedy := serverRefusal(&serverRefused{err}, system)
			if !inOrder(remedy, order...) || strings.Count(remedy, StopTheirServer) != 1 {
				t.Errorf("%s: %q", system, remedy)
			}
		}
	}
	if !strings.Contains(restartOwnServer, "ends whatever you are running") {
		t.Errorf("restarting one's own server costs one's own runs: %q", restartOwnServer)
	}
}

// A variable that points adb elsewhere, and a server that has gone, are nobody's program to stop.
func TestAServerThatIsNobodyElsesIsNotToBeStopped(t *testing.T) {
	_, refusal := ServerAddress(func(name string) string {
		return map[string]string{"ANDROID_ADB_SERVER_ADDRESS": "10.0.0.9"}[name]
	})
	for _, err := range []error{&serverPointed{refusal}, &serverGone{"127.0.0.1:5037"}} {
		if _, remedy := serverRefusal(&serverRefused{err}, "darwin"); strings.Contains(remedy, "kill-server") || remedy == "" {
			t.Errorf("%v: %q", err, remedy)
		}
	}
	if _, remedy := serverRefusal(&serverRefused{errors.New("did not take the connection")}, "darwin"); !strings.Contains(remedy, "your own adb") {
		t.Errorf("this account's own server: %q", remedy)
	}
}

// An emulator of one's own comes first, and somebody else's is left running.
func TestSomebodyElsesEmulatorIsLeftRunning(t *testing.T) {
	if r := emulatorRemedy("id -un 1002"); !inOrder(r, "Start an emulator of your own", "id -un 1002", "If it is yours", "leave it running") {
		t.Error(r)
	}
	if r := emulatorRemedy(""); strings.Contains(r, "close") {
		t.Error(r)
	}
}
