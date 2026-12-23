package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/appium"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/doctor"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/liveview"
)

// anAppiumThatNotesItsFolder is a stand-in for Appium, alone on PATH, and the folders it was started in, one on a line. The test itself stands in a project.
func anAppiumThatNotesItsFolder(t *testing.T) (home string, startedIn func() []string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	home = t.TempDir()
	bin, mark := t.TempDir(), filepath.Join(home, "started-in")
	writeFile(t, filepath.Join(bin, "appium"), []byte("#!/bin/sh\npwd -P >> '"+mark+"'\necho 3.1.0\n"), 0o755)
	for name, value := range map[string]string{"PATH": bin, "HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, "config"),
		"ANDROID_HOME": "", "ANDROID_SDK_ROOT": "", "JAVA_HOME": "", "NTH_AGENT_APPIUM": "", "APPIUM_HOME": ""} {
		t.Setenv(name, value)
	}
	t.Chdir(t.TempDir())
	whole, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	return whole, func() []string {
		noted, err := os.ReadFile(mark)
		if err != nil {
			t.Fatalf("appium was not started: %v", err)
		}
		return strings.Split(strings.TrimSpace(string(noted)), "\n")
	}
}

// EVERY PLACE THAT STARTS APPIUM STARTS IT IN THE PERSON'S HOME FOLDER: the live view's question, doctor, and what connect tells the farm of each phone.
func TestEveryPlaceStartsAppiumInThePersonsHomeFolder(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	home, startedIn := anAppiumThatNotesItsFolder(t)
	liveViewJudge(context.Background(), &liveview.Chooser{})(inventory.Android, "R5CT30ABCDE")
	if got := startedIn(); len(got) != 1 || got[0] != home {
		t.Errorf("for the live view it was started in %v, want %s", got, home)
	}
	want := reflect.ValueOf(appium.Run).Pointer()
	if got := reflect.ValueOf(doctor.RealEnv("", nil, nil, "", "", "", nil, nil, "", nil).Run).Pointer(); got != want {
		t.Error("doctor starts programs in a way of its own")
	}
	if n := strings.Count(string(source), "exec.Command"); n != 0 {
		t.Errorf("main.go starts a program in a way of its own, %d times", n)
	}
}

// …and the whole of doctor, as a person runs it. ONLY ON LINUX: on a Mac it would ask the computer's own usbmuxd for phones.
func TestDoctorStartsAppiumInThePersonsHomeFolder(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("on a Mac doctor would ask the computer's own usbmuxd")
	}
	home, startedIn := anAppiumThatNotesItsFolder(t)
	var stdout, stderr strings.Builder
	run([]string{"doctor", "--json", "--platforms", "android"}, strings.NewReader(""), &stdout, &stderr)
	for _, folder := range startedIn() {
		if folder != home {
			t.Errorf("appium was started in %s", folder)
		}
	}
}
