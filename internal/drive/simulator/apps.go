package simulator

import (
	"bufio"
	"bytes"
	"context"
	"debug/macho"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/drive"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/simhelper"
)

// ── THE APPS, AND WHAT ONE OF THEM WROTE ─────────────────────────────────────────────────────────────────────────────
//
// None of it needs the helper. On a simulator all of it is simctl's; on a real iPhone it is phone.go's.

func (h *hand) Apps(ctx context.Context) ([]drive.App, error) {
	h.first(ctx)
	return h.at.apps(ctx)
}

func (h *hand) Log(ctx context.Context, app string, onlyErrors bool, most int) ([]string, bool, error) {
	h.first(ctx)
	if simhelper.IsHelper(app) { // the agent's own, of which the person knows nothing
		return nil, false, nil
	}
	return h.at.log(ctx, app, onlyErrors, most)
}

func (h *aSimulator) simctl(ctx context.Context, what string, args ...string) (string, error) {
	return drive.Timed(ctx, what, func() (string, error) {
		ctx, stop := context.WithTimeout(ctx, drive.AnswerWithin)
		defer stop()
		said, err := h.on.Mac.Simctl(ctx, args...)
		if err != nil {
			return "", soon(ctx, err)
		}
		return string(said), nil
	})
}

// apps is every app but the helper, which is this agent's own.
func (h *aSimulator) apps(ctx context.Context) ([]drive.App, error) {
	said, err := h.simctl(ctx, "apps", "listapps", h.sim.UDID)
	if err != nil {
		return nil, err
	}
	var listed map[string]struct {
		Type string `plist:"ApplicationType"`
		Name string `plist:"CFBundleDisplayName"`
		Also string `plist:"CFBundleName"`
	}
	if _, err := plist.Unmarshal([]byte(said), &listed); err != nil {
		return nil, errors.New("Xcode gave a list of apps that is none")
	}
	var apps []drive.App
	for id, app := range listed {
		if simhelper.IsHelper(id) {
			continue
		}
		name := app.Name
		if name == "" {
			name = app.Also
		}
		apps = append(apps, drive.App{ID: id, Name: name, Icon: id != springboard, Installed: app.Type == "User"})
	}
	slices.SortFunc(apps, func(a, b drive.App) int { return strings.Compare(a.ID, b.ID) })
	return apps, nil
}

func (h *hand) HasIcon(ctx context.Context, app string) (bool, error) {
	apps, err := h.Apps(ctx)
	return slices.ContainsFunc(apps, func(a drive.App) bool { return a.ID == app && a.Icon }), err
}

func (h *hand) AppsChanged() {}

// processes is the process of each app that runs. iOS names it in its list of services: "4242	0	UIKitApplication:com.example.shop[1a2b][…]".
func (h *aSimulator) processes(ctx context.Context) (map[string]int, error) {
	said, err := h.simctl(ctx, "processes", "spawn", h.sim.UDID, "launchctl", "list")
	if err != nil {
		return nil, err
	}
	running := map[string]int{}
	for line := range strings.Lines(said) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 3 {
			continue
		}
		app, ok := strings.CutPrefix(f[2], "UIKitApplication:")
		pid, err := strconv.Atoi(f[0]) // "-" is an app that does not run
		if app, _, _ = strings.Cut(app, "["); ok && err == nil {
			running[app] = pid
		}
	}
	return running, nil
}

// logFor is how far back a log is read. All of it would be the Mac's to keep for days.
const logFor = "1h"

// log is what the app's own process wrote.
//
// THE PROCESS IS WHAT KEEPS A PASSWORD OUT: Apple's typing service writes what is typed to the simulator's log, and it is another process. What
// Apple's own libraries write in the app's process is left out too, since it is nearly all of the log and nobody's who makes the app.
func (h *aSimulator) log(ctx context.Context, app string, onlyErrors bool, most int) (lines []string, running bool, err error) {
	processes, err := h.processes(ctx)
	if err != nil {
		return nil, false, err
	}
	pid, running := processes[app]
	if !running {
		return h.crashed(ctx, app, time.Time{}), false, nil
	}
	which := fmt.Sprintf("processIdentifier == %d AND eventType == logEvent AND NOT subsystem BEGINSWITH 'com.apple.'", pid)
	if onlyErrors {
		which += " AND messageType IN {16, 17}" // error and fault; iOS has no warning
	}
	said, err := h.simctl(ctx, "log", "spawn", h.sim.UDID, "log", "show", "--style", "ndjson", "--last", logFor, "--predicate", which)
	if err != nil {
		return nil, true, err
	}
	lines = logLines(said, pid)
	return lines[max(0, len(lines)-most):], true, nil
}

// logLines is the log's lines as they are told: the time, what is wrong when something is, and the words. Each is held to the process again.
func logLines(said string, pid int) []string {
	var lines []string
	for line := range strings.Lines(said) {
		var e struct {
			Timestamp, MessageType, EventMessage, Category string
			ProcessID                                      int
		}
		if json.Unmarshal([]byte(line), &e) != nil || e.ProcessID != pid || strings.TrimSpace(e.EventMessage) == "" {
			continue // the last line of the answer counts the others
		}
		_, at, _ := strings.Cut(e.Timestamp, " ")
		wrong := ""
		if e.MessageType == "Error" || e.MessageType == "Fault" {
			wrong = strings.ToLower(e.MessageType)
		}
		lines = append(lines, logLine(at[:min(len(at), 8)], wrong, e.Category, e.EventMessage))
	}
	return lines
}

// logLine is one line of a log as it is told: "18:48:56 error [cart] no such tray".
func logLine(at, wrong, category, words string) string {
	if wrong != "" {
		at += " " + wrong
	}
	if category != "" {
		at += " [" + category + "]"
	}
	return at + " " + strings.Join(strings.Fields(words), " ")
}

// ── AN APP TO INSTALL ────────────────────────────────────────────────────────────────────────────────────────────────

// Installable: a simulator takes an .app folder that Xcode built for a simulator, and an iPhone what phone_install.go says. Whatever else it is
// given is refused before it is tried, with what it is and what to give instead.
func (d *Driver) Installable(id, path string) (fs.FileInfo, error) {
	if phone, ok := d.phone(id); ok {
		return d.fitsAnIPhone(phone, path)
	}
	name := drive.Clipped(filepath.Base(path), 80)
	if !filepath.IsAbs(path) {
		return nil, drive.Sayf("%s is not a whole path. Give the whole path of the .app folder, from the root of the disk.", drive.Clipped(path, 200))
	}
	info, err := os.Stat(path)
	switch ending := strings.ToLower(filepath.Ext(path)); {
	case err != nil:
		return nil, drive.Sayf("There is nothing at %s on this computer. Give the whole path of the app's .app folder.", drive.Clipped(path, 200))
	case ending == ".ipa":
		return nil, drive.Sayf("%s is made for real iPhones, and a simulator cannot install it. Give the .app folder Xcode builds for a simulator.", name)
	case ending == ".apk":
		return nil, drive.Sayf("%s is an Android app. Give the .app folder Xcode builds for a simulator.", name)
	case ending != ".app" || !info.IsDir():
		return nil, drive.Sayf("%s is not an .app folder. Give the .app folder Xcode builds for a simulator.", name)
	}
	program, forSimulator, err := builtFor(path)
	switch {
	case err != nil:
		return nil, drive.Sayf("%s holds no app that can be read. Build it again in Xcode, then give its .app folder.", name)
	case !forSimulator:
		return nil, drive.Sayf("%s was built for a real iPhone, and a simulator cannot run it. Build it for a simulator in Xcode, then give that .app folder.", name)
	}
	return program, nil
}

// builtFor reads what an .app folder is: its program, which changes with every build, and whether that program was built for a simulator.
// The program says so itself; an Info.plist may not.
func builtFor(app string) (program fs.FileInfo, forSimulator bool, err error) {
	var info struct {
		Program   string   `plist:"CFBundleExecutable"`
		Platforms []string `plist:"CFBundleSupportedPlatforms"`
	}
	data, err := os.ReadFile(filepath.Join(app, "Info.plist"))
	if err != nil {
		return nil, false, err
	}
	if _, err := plist.Unmarshal(data, &info); err != nil || info.Program == "" || filepath.Base(info.Program) != info.Program {
		return nil, false, errors.New("no program is named")
	}
	path := filepath.Join(app, info.Program)
	if program, err = os.Stat(path); err != nil || !program.Mode().IsRegular() {
		return nil, false, errors.New("its program is not there")
	}
	switch platforms := machoPlatforms(path); {
	case len(platforms) > 0:
		return program, slices.Contains(platforms, platformIOSSimulator), nil
	case len(info.Platforms) > 0:
		return program, slices.Contains(info.Platforms, "iPhoneSimulator"), nil
	}
	return nil, false, errors.New("it does not say what it was built for")
}

// The platforms a Mach-O program names in its LC_BUILD_VERSION load command.
const (
	loadBuildVersion     = 0x32
	platformIOSSimulator = 7
)

// machoPlatforms is the platform of each part of a program, none when it is no Mach-O program or names none.
func machoPlatforms(path string) []uint32 {
	var files []*macho.File
	if fat, err := macho.OpenFat(path); err == nil {
		defer fat.Close()
		for _, arch := range fat.Arches {
			files = append(files, arch.File)
		}
	} else if one, err := macho.Open(path); err == nil {
		defer one.Close()
		files = append(files, one)
	}
	var platforms []uint32
	for _, f := range files {
		for _, load := range f.Loads {
			raw := load.Raw()
			if len(raw) >= 12 && f.ByteOrder.Uint32(raw) == loadBuildVersion {
				platforms = append(platforms, f.ByteOrder.Uint32(raw[8:]))
			}
		}
	}
	return platforms
}

// ── A CRASH ──────────────────────────────────────────────────────────────────────────────────────────────────────────

const (
	crashMost   = 16 << 20 // a report is some 30 KB
	crashFrames = 12
)

// crash is what is read of one of macOS's reports: a line about it, and then the report itself.
type crash struct {
	ProcPath  string
	Exception struct{ Type, Signal, Subtype string }
	// Termination is who ended the app and why, when that was not the app itself.
	Termination struct {
		Indicator string
		Reasons   []string
	}
	ASI            map[string][]string // the app's own last words: what a failed check said
	FaultingThread int
	Threads        []struct {
		Frames []struct {
			Symbol     string
			SourceFile string
			SourceLine int
			ImageIndex int
		}
	}
	UsedImages []struct{ Name string }
}

// crashed is the last crash of app on this simulator since then, nil when macOS kept none.
func (h *aSimulator) crashed(_ context.Context, app string, since time.Time) []string {
	entries, _ := os.ReadDir(h.on.Crashes)
	type kept struct {
		path string
		at   time.Time
	}
	var reports []kept
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && filepath.Ext(e.Name()) == ".ips" && info.Size() < crashMost && !info.ModTime().Before(since) {
			reports = append(reports, kept{filepath.Join(h.on.Crashes, e.Name()), info.ModTime()})
		}
	}
	slices.SortFunc(reports, func(a, b kept) int { return b.at.Compare(a.at) })
	for _, r := range reports {
		if lines := h.crashIn(r.path, app); lines != nil {
			return lines
		}
	}
	return nil
}

func (h *aSimulator) crashIn(path, app string) []string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	// Another one's is of the same app on another simulator, or on the Mac.
	lines, _ := crashOf(app, file, func(program string) bool { return strings.Contains(program, "/"+h.sim.UDID+"/") })
	return lines
}

// crashOf reads one report, and when it was written: nil when it is not app's, or of a program that is not ours to tell of.
func crashOf(app string, report io.Reader, ours func(program string) bool) (lines []string, at string) {
	in := bufio.NewReader(report)
	first, err := in.ReadBytes('\n') // whose it is, so that no other app's report is read further
	var about struct{ BundleID, Timestamp string }
	if err != nil || json.Unmarshal(first, &about) != nil || about.BundleID != app {
		return nil, ""
	}
	var rest bytes.Buffer
	var c crash
	if _, err := rest.ReadFrom(in); err != nil || json.Unmarshal(rest.Bytes(), &c) != nil || !ours(c.ProcPath) {
		return nil, ""
	}
	return c.lines(about.Timestamp), about.Timestamp
}

func (c crash) lines(at string) []string {
	lines := []string{strings.TrimSpace(at[:min(len(at), 19)] + " crashed: " + strings.Join(strings.Fields(c.Exception.Type+" "+c.Exception.Signal), ", "))}
	if c.Exception.Subtype != "" {
		lines = append(lines, c.Exception.Subtype)
	}
	if c.Termination.Indicator != "" && c.Exception.Signal == "" {
		lines = append(lines, c.Termination.Indicator)
	}
	lines = append(lines, c.Termination.Reasons...)
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for name := range c.ASI {
			if !yield(name) {
				return
			}
		}
	}) {
		for _, said := range c.ASI[name] {
			lines = append(lines, strings.Join(strings.Fields(said), " "))
		}
	}
	if c.FaultingThread < 0 || c.FaultingThread >= len(c.Threads) {
		return lines
	}
	for _, f := range c.Threads[c.FaultingThread].Frames[:min(len(c.Threads[c.FaultingThread].Frames), crashFrames)] {
		image, where := "", ""
		if f.ImageIndex >= 0 && f.ImageIndex < len(c.UsedImages) {
			image = c.UsedImages[f.ImageIndex].Name
		}
		if f.SourceFile != "" {
			where = fmt.Sprintf(" (%s:%d)", f.SourceFile, f.SourceLine)
		}
		lines = append(lines, strings.TrimSpace("at "+strings.TrimSpace(image+" "+f.Symbol)+where))
	}
	return lines
}

// Crashed is how app died after it was touched: what its report says first, "" when no report of it since is kept.
func (h *hand) Crashed(ctx context.Context, app string, since time.Time) string {
	lines := h.at.crashed(ctx, app, since)
	if len(lines) == 0 {
		return ""
	}
	_, how, _ := strings.Cut(lines[0], " crashed: ")
	if len(lines) > 1 && !strings.HasPrefix(lines[1], "at ") {
		how += ". " + lines[1]
	}
	return how
}
