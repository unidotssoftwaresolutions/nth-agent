package drive

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/android"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

func asJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// What is typed goes through a real shell here, with a stand-in `input` that writes its arguments down: no character of it may be
// read as anything but text.
func TestNoCharacterOfATextIsReadByTheShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the phone's shell is a POSIX one, and Windows has none to stand in for it")
	}
	dir := t.TempDir()
	got := filepath.Join(dir, "got")
	if err := os.WriteFile(filepath.Join(dir, "input"), []byte("#!/bin/sh\nprintf '%s|%s\\n' \"$1\" \"$2\" >> "+got+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d := &Desk{Ask: func(ctx context.Context, q android.Question) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", q.Args[3])
		cmd.Stdin = strings.NewReader(q.Input)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		return cmd.CombinedOutput()
	}}
	for text, want := range map[string]string{
		`$(reboot) "a" 'b' \ ; & | < > * ~ #`: `text|$(reboot)%s"a"%s'b'%s\%s;%s&%s|%s<%s>%s*%s~%s#` + "\n",
		" -n":                                 "text|%s-n\n",
		"100%s x":                             "text|100%\ntext|s%sx\n",
		"%s%s":                                "text|%\ntext|s%\ntext|s\n",
	} {
		_ = os.Remove(got)
		if err := d.typeText(context.Background(), &phone{Offerable: inventory.Offerable{ID: "X"}}, text); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if b, _ := os.ReadFile(got); string(b) != want {
			t.Fatalf("%q was typed as %q, want %q", text, b, want)
		}
	}
}

func TestAShortSecretIsTakenOutOnlyWhereItStandsAlone(t *testing.T) {
	d := &Desk{}
	d.remember("123")
	d.remember("hunter2")
	if got := d.mask(`code 123, order 41235, hunter2x`); got != "code ••••, order 41235, ••••x" {
		t.Fatal(got)
	}
}
