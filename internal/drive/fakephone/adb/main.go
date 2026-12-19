// Command adb is the stand-in phone (package fakephone) behind adb's own command line, for a test or a transcript of the whole
// program: it is built as `adb`, put first on PATH, and keeps the phone in phone.json beside itself. It is in no release.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

func main() {
	self, _ := os.Executable()
	state := filepath.Join(filepath.Dir(self), "phone.json")
	input, _ := io.ReadAll(os.Stdin)
	var broken error
	out, err := fakephone.Serve(func(what func(*fakephone.Phone)) {
		// The agent asks several things at once, and the phone is one file: each waits its turn, and none sleeps in it.
		turn := state + ".turn"
		for began := time.Now(); os.Mkdir(turn, 0o700) != nil && time.Since(began) < 20*time.Second; {
			time.Sleep(2 * time.Millisecond)
		}
		defer os.Remove(turn)
		phone, err := fakephone.Load(state)
		if err != nil { // what follows is said of a phone nobody keeps
			broken, phone = err, fakephone.New()
		}
		what(phone)
		if broken == nil {
			broken = phone.Save(state)
		}
	}, os.Args[1:], string(input))
	_, _ = os.Stdout.Write(out)
	if err == nil {
		err = broken
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
