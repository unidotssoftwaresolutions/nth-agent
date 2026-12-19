// Command adb is the stand-in phone (package fakephone) behind adb's own command line, for a test or a transcript of the whole
// program: it is built as `adb`, put first on PATH, and keeps the phone in phone.json beside itself. It is in no release.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/state"
)

func main() {
	self, _ := os.Executable()
	dir := filepath.Dir(self)
	kept := filepath.Join(dir, "phone.json")
	input, _ := io.ReadAll(os.Stdin)
	var broken error
	out, err := fakephone.Serve(context.Background(), func(what func(*fakephone.Phone)) {
		// The agent asks several things at once, and the phone is one file: each waits its turn, and none sleeps in it. The agent also stops a
		// question it no longer needs, perhaps in the middle of its turn, so the turn is a lock the system lets go of with the program.
		done, err := state.HoldConnect(dir)
		for ; errors.Is(err, state.ErrAnotherConnect); done, err = state.HoldConnect(dir) {
			time.Sleep(2 * time.Millisecond)
		}
		if err != nil {
			broken = err
			return
		}
		defer done()
		phone, err := fakephone.Load(kept)
		if err != nil { // what follows is said of a phone nobody keeps
			broken, phone = err, fakephone.New()
		}
		what(phone)
		if broken == nil {
			broken = phone.Save(kept)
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
