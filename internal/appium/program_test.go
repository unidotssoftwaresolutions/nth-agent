package appium

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// saysWhere puts a stand-in for a program on PATH, alone there, that says the folder it was started in and the APPIUM_HOME it was given.
func saysWhere(t *testing.T, names ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	bin := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\npwd -P\necho \"$APPIUM_HOME\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

func real(t *testing.T, folder string) string {
	t.Helper()
	at, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestAppiumIsStartedInThePersonsHomeFolder(t *testing.T) {
	saysWhere(t, Program, "node")
	home, project := t.TempDir(), t.TempDir()
	t.Chdir(project)
	for _, c := range []struct{ name, home, appiumHome, where, given string }{
		{Program, home, "", real(t, home), ""},
		{Program, home, "/opt/appium", real(t, home), "/opt/appium"},
		{Program, home, "drivers", real(t, home), filepath.Join(real(t, project), "drivers")}, // a folder named from the agent's own stays that folder
		{Program, filepath.Join(home, "gone"), "", "/", ""},
		{Program, "", "", "/", ""},
		{"node", home, "", real(t, project), ""},
	} {
		t.Setenv("HOME", c.home)
		t.Setenv("APPIUM_HOME", c.appiumHome)
		said, err := Run(context.Background(), c.name)
		if err != nil {
			t.Fatal(err)
		}
		where, given, _ := strings.Cut(strings.TrimSuffix(said, "\n"), "\n")
		if given != "" && filepath.Base(given) == "drivers" {
			given = filepath.Join(real(t, filepath.Dir(given)), "drivers")
		}
		if where != c.where || given != c.given {
			t.Errorf("%+v was started in %s with %q", c, where, given)
		}
	}
}

func TestWhatAppiumSaysAndHowItEndsIsPassedOn(t *testing.T) {
	saysWhere(t)
	if _, err := Run(context.Background(), Program); err == nil || !strings.Contains(err.Error(), exec.ErrNotFound.Error()) {
		t.Errorf("one that is not here gives %v", err)
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	saysWhere(t, Program)
	if _, err := Run(stopped, Program); err == nil {
		t.Error("it ran after it was told to stop")
	}
}
