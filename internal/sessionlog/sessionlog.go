// Package sessionlog keeps, on this computer alone, what an AI tool did to a phone through `nth-agent mcp`: one file a session,
// one line an action. Nothing sends a file of it anywhere.
//
// WHAT IS BOUNDED: a file holds at most MaxBytes, the newest MaxSessions are kept, and none longer than MaxAge. A session's file
// is made at its first action, so an AI tool that starts the agent and uses nothing leaves nothing.
package sessionlog

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
)

// The bounds.
const (
	MaxBytes    = 5 << 20
	MaxSessions = 20
	MaxAge      = 30 * 24 * time.Hour
)

// Version is the shape of a record, for whoever reads it later.
const Version = 1

// Session is the first line of a file.
type Session struct {
	Version    int       `json:"version"`
	Started    time.Time `json:"started"`
	Agent      string    `json:"agent"`            // this agent's version
	AITool     string    `json:"aiTool,omitempty"` // as it names itself
	Protocol   string    `json:"protocol,omitempty"`
	ReadOnly   bool      `json:"readOnly"`
	AppChanges bool      `json:"appChanges"`
}

// Device is the phone an action was on.
type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Android  string `json:"android,omitempty"`
	IOS      string `json:"ios,omitempty"`
	Emulator bool   `json:"emulator,omitempty"` // an emulator or a simulator
	Platform string `json:"-"`                  // as its driver names it, for this session's own tests; the file says it by the field above
}

// Size is the phone's screen, in its own pixels, as it was turned.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Point is a place in the phone's own pixels.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Element is what an action touched: the attributes NthCase's Recorder reads of an Android element, by Android's own names. A
// field's text is what somebody typed, so it is left out, and TextKept says so.
type Element struct {
	Class       string `json:"class"`
	ResourceID  string `json:"resource-id,omitempty"`
	ContentDesc string `json:"content-desc,omitempty"`
	Text        string `json:"text,omitempty"`
	Package     string `json:"package,omitempty"`
	Clickable   bool   `json:"clickable"`
	Enabled     bool   `json:"enabled"`
	Scrollable  bool   `json:"scrollable"`
	Checkable   bool   `json:"checkable"`
	Checked     bool   `json:"checked"`
	Password    bool   `json:"password"`
	Bounds      string `json:"bounds"`
	TextKept    *bool  `json:"textKept,omitempty"`
}

// Step is the action as NthCase's Recorder would keep it. Kind, Selector, Instruction, Value, Direction and ScrollContainer are
// the Recorder's own fields.
type Step struct {
	Kind        string `json:"kind"`
	Selector    string `json:"selector,omitempty"`
	Unique      bool   `json:"unique"`      // the selector's handle named one element by itself
	Addressable bool   `json:"addressable"` // false: nothing under the action has an address, and only its place is known
	Instruction string `json:"instruction"`
	// Said is the AI tool's own words for what the step does, when it gave them.
	Said string `json:"said,omitempty"`
	// SaidTaken: nothing named what was touched, so Instruction is the AI tool's own words, taken as they came. A test makes its sentence
	// again from what was touched (internal/teststeps). A line without it, as 0.8.1 and before wrote every line, reads as the agent's own
	// words: a test is only ever made of the session in the running agent's memory, never of a file.
	SaidTaken bool   `json:"saidTaken,omitempty"`
	Value     string `json:"value,omitempty"`
	// Secret: a value was typed and is not kept.
	Secret bool `json:"secret,omitempty"`
	// Direction is the way the finger moved, as the Recorder has it. Instruction says which way the person looked, which is the other way.
	Direction       Finger `json:"direction,omitempty"`
	ScrollContainer string `json:"scrollContainer,omitempty"`
	// Anchor: what was touched is named like other elements, and Selector finds it by this text near it, which no other element shows, never by
	// its place among them. AnchorSelector is that text's own address: a scroll until the element shows scrolls until it shows.
	Anchor         string `json:"anchor,omitempty"`
	AnchorSelector string `json:"anchorSelector,omitempty"`
	// ByPlace: what was touched is named like other elements and nothing near it shows a text of its own, so Selector counts its place among
	// them, which on another device may be another element's.
	ByPlace bool `json:"byPlace,omitempty"`
	// Texts is the texts of the screen that Selector and ScrollContainer find their element by. For the running agent's own reading alone: what the log
	// holds of them stands in the addresses themselves.
	Texts []string `json:"-"`
}

// Finger is the way a finger moves over the screen: up, down, left or right. A finger that moves up brings in what is further down.
type Finger string

// Hidden is what stands in a record where a secret was.
const Hidden = "••••"

// Entry is one action.
type Entry struct {
	Number        int            `json:"number,omitempty"` // its place in the session, from 1; counted when a session is read, and not in the file
	At            time.Time      `json:"at"`
	TookMs        int64          `json:"tookMs"`
	Tool          string         `json:"tool"`
	Device        *Device        `json:"device,omitempty"`
	Arguments     map[string]any `json:"arguments,omitempty"`
	App           string         `json:"app,omitempty"` // the app in front before the action
	Activity      string         `json:"activity,omitempty"`
	Screen        *Size          `json:"screen,omitempty"`
	Point         *Point         `json:"point,omitempty"`
	Element       *Element       `json:"element,omitempty"`
	InWebPage     bool           `json:"inWebPage,omitempty"` // what it was on is inside a web page that the app shows
	Step          *Step          `json:"step,omitempty"`
	ScreenChanged *bool          `json:"screenChanged,omitempty"`
	AppAfter      string         `json:"appAfter,omitempty"`
	OK            bool           `json:"ok"`
	Told          string         `json:"told"`          // what the AI tool was answered, in a line or two
	Asked         []Asked        `json:"adb,omitempty"` // what the phone was asked

	// Question: a question of the system's own stood in front of the app (drive.Look.Question). Android's questions for a permission are told by
	// their app instead, and never set it.
	Question bool `json:"systemQuestion,omitempty"`
	// Asks: the app in front was, or was not, the one the platform asks for permissions with (drive.Look.Asks); nil when nobody said, and then its name
	// does. For the running agent's own reading alone: it is what the phone said, and no line of the log holds it.
	Asks *bool `json:"-"`
}

// Asked is one question asked of adb in an action, or several of a kind that were asked side by side. At is when the first was asked, in
// milliseconds after the action began: below zero for one asked while the AI tool was thinking. TookMs is from then to the last answer.
type Asked struct {
	What   string `json:"what"`
	At     int64  `json:"at"`
	TookMs int64  `json:"tookMs"`
	Times  int    `json:"times,omitempty"`  // how many, when more than one
	EachMs int64  `json:"eachMs,omitempty"` // how long one of them took, on average
}

// full is the last line of a file that reached MaxBytes.
type full struct {
	Full time.Time `json:"full"`
}

// Folder is where the sessions are, in the agent's state folder.
func Folder(stateFolder string) string { return filepath.Join(stateFolder, "mcp-sessions") }

var named = regexp.MustCompile(`^(\d{8}T\d{6}Z)-[0-9a-f]{8}\.jsonl$`)

const stamp = "20060102T150405Z"

// Log writes one session.
type Log struct {
	Folder  string
	Session func() Session // read when the file is made
	Now     func() time.Time

	mu      sync.Mutex
	file    *os.File
	written int
	full    bool
	err     error
}

// Add writes one action. The first one makes the file, and drops the sessions past the bounds.
func (l *Log) Add(e Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.full || l.err != nil {
		return l.err
	}
	if l.file == nil {
		if l.err = l.begin(); l.err != nil {
			return l.err
		}
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if l.written+len(line)+256 > MaxBytes {
		l.full = true
		line, _ = json.Marshal(full{l.Now().UTC()})
	}
	return l.line(line)
}

func (l *Log) line(line []byte) error {
	n, err := l.file.Write(append(line, '\n'))
	l.written += n
	return err
}

func (l *Log) begin() error {
	if l.Now == nil {
		l.Now = time.Now
	}
	if err := os.MkdirAll(l.Folder, 0o700); err != nil {
		return err
	}
	if err := private.Folder(l.Folder); err != nil {
		return err
	}
	session := l.Session()
	session.Version, session.Started = Version, l.Now().UTC()
	prune(l.Folder, session.Started)
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	path := filepath.Join(l.Folder, session.Started.Format(stamp)+"-"+hex.EncodeToString(random)+".jsonl")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := private.File(path); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}
	l.file = file
	line, err := json.Marshal(map[string]any{"session": session})
	if err != nil {
		return err
	}
	return l.line(line)
}

// Path is the session's file, "" before its first action.
func (l *Log) Path() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return ""
	}
	return l.file.Name()
}

// Close ends the session's file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	return l.file.Close()
}

// sessions is every session file in folder, the newest first. A file that is not named as one is no concern of ours.
func sessions(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && named.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names, nil
}

// prune leaves room for one session more, and drops what is older than MaxAge.
func prune(folder string, now time.Time) {
	names, _ := sessions(folder)
	for i, name := range names {
		started, err := time.Parse(stamp, named.FindStringSubmatch(name)[1])
		if i >= MaxSessions-1 || (err == nil && now.Sub(started) > MaxAge) {
			_ = os.Remove(filepath.Join(folder, name))
		}
	}
}

// Read is one session as it was kept.
type Read struct {
	Path    string  `json:"path"`
	Session Session `json:"session"`
	Entries []Entry `json:"actions"`
	Full    bool    `json:"full"` // it reached its bound, and later actions are not in it
}

// ErrNone is a folder with no session in it.
var ErrNone = errors.New("no session is kept on this computer")

// Last is the newest session in folder. A last line cut short (the computer stopped while it was written) is left out.
func Last(folder string) (Read, error) {
	names, err := sessions(folder)
	if err != nil {
		return Read{}, err
	}
	if len(names) == 0 {
		return Read{}, ErrNone
	}
	path := filepath.Join(folder, names[0])
	file, err := os.Open(path)
	if err != nil {
		return Read{}, err
	}
	defer file.Close()
	read := Read{Path: path, Entries: []Entry{}}
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, MaxBytes+1)
	for lines.Scan() {
		var line struct {
			Session *Session   `json:"session"`
			Full    *time.Time `json:"full"`
			Entry
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		switch {
		case line.Session != nil:
			read.Session = *line.Session
		case line.Full != nil:
			read.Full = true
		default:
			line.Entry.Number = len(read.Entries) + 1
			read.Entries = append(read.Entries, line.Entry)
		}
	}
	return read, lines.Err()
}
