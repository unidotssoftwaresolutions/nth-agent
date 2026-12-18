package sessionlog

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func at(folder string, now *time.Time) *Log {
	return &Log{Folder: folder, Now: func() time.Time { return *now }, Session: func() Session { return Session{Agent: "1", AITool: "tester"} }}
}

func TestASessionIsKeptAndReadBack(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "mcp-sessions")
	if _, err := Last(folder); !errors.Is(err, ErrNone) {
		t.Fatalf("%v", err)
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	l := at(folder, &now)
	defer l.Close()
	if l.Path() != "" {
		t.Fatal("a session that did nothing leaves a file")
	}
	for _, tool := range []string{"elements", "tap"} {
		if err := l.Add(Entry{At: now, Tool: tool, OK: true, Told: "done", Step: &Step{Kind: "tap", Selector: "accessibility-id=Reset"}}); err != nil {
			t.Fatal(err)
		}
	}
	read, err := Last(folder)
	if err != nil || len(read.Entries) != 2 || read.Entries[1].Step.Selector != "accessibility-id=Reset" || read.Session.AITool != "tester" || read.Session.Version != Version {
		t.Fatalf("%+v %v", read, err)
	}
	if info, err := os.Stat(l.Path()); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", info.Mode(), err)
	}
	// A line cut short is left out, and the rest is still read.
	f, _ := os.OpenFile(l.Path(), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"at":"2026`)
	_ = f.Close()
	if read, err := Last(folder); err != nil || len(read.Entries) != 2 {
		t.Fatalf("%+v %v", read, err)
	}
}

func TestTheLogIsBounded(t *testing.T) {
	folder := t.TempDir()
	other := filepath.Join(folder, "notes.txt")
	if err := os.WriteFile(other, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	for range MaxSessions + 5 {
		l := at(folder, &now)
		if err := l.Add(Entry{Tool: "tap"}); err != nil {
			t.Fatal(err)
		}
		_ = l.Close()
		now = now.Add(time.Minute)
	}
	if names, _ := sessions(folder); len(names) != MaxSessions {
		t.Fatalf("%d sessions are kept", len(names))
	}
	now = now.Add(MaxAge + time.Hour)
	l := at(folder, &now)
	defer l.Close()
	big := strings.Repeat("x", 1<<20)
	for range 8 {
		if err := l.Add(Entry{Tool: "logs", Told: big}); err != nil {
			t.Fatal(err)
		}
	}
	names, _ := sessions(folder)
	if len(names) != 1 {
		t.Fatalf("sessions older than %v are kept: %v", MaxAge, names)
	}
	if info, _ := os.Stat(l.Path()); info.Size() > MaxBytes {
		t.Fatalf("the file holds %d bytes", info.Size())
	}
	if read, err := Last(folder); err != nil || !read.Full || len(read.Entries) != 4 {
		t.Fatalf("full=%v entries=%d %v", read.Full, len(read.Entries), err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("a file that is no session was removed")
	}
}
