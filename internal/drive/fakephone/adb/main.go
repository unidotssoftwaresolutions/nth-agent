// Command adb is the stand-in phone (package fakephone) behind adb's own command line, for a test or a transcript of the whole
// program: it is built as `adb`, put first on PATH, and keeps the phone in phone.json beside itself. It is in no release.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive/fakephone"
)

func main() {
	self, _ := os.Executable()
	state := filepath.Join(filepath.Dir(self), "phone.json")
	phone, err := fakephone.Load(state)
	if err == nil {
		input, _ := io.ReadAll(os.Stdin)
		var out []byte
		out, err = phone.Answer(os.Args[1:], string(input))
		_, _ = os.Stdout.Write(out)
		if kept := phone.Save(state); err == nil {
			err = kept
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
