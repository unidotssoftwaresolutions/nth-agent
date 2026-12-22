package wda

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ── ONE APP ON A REAL IPHONE, FROM OUTSIDE ───────────────────────────────────────────────────────────────────────────
//
// What Apple's devicectl does for the helper app on an iPhone (internal/simhelper), and for an app of the person's that their own AI tool names
// (internal/drive/simulator): put it there, start it, find its process, end it, take it off. Each call names ONE phone by its UDID and ONE app
// by its whole bundle id. Nothing is chosen by a name or by a part of one. No list of the phone's processes leaves this package, and of its
// crash reports only those of the one program that was named are asked for. The list of its apps leaves it for the AI tool alone (Apps).

const (
	// askWithin bounds one short question or command. On the cable each took less than a second.
	askWithin = 30 * time.Second
	// launchWithin is longer: devicectl itself waits 10 seconds before it says that a phone is locked.
	launchWithin = 45 * time.Second
	// installWithin is for the megabytes of an app of the person's, and for a phone that Xcode has to get ready first.
	installWithin = 5 * time.Minute
)

// PhoneState is what devicectl knows of one real iPhone. What it does not say stays empty.
type PhoneState struct {
	UDID, Name, IOS string
	Pairing         string // "paired"
	DeveloperMode   string // "enabled", "disabled"
}

// PhoneStates is every real iPhone devicectl knows, on the cable or not.
func PhoneStates(ctx context.Context, run Runner) ([]PhoneState, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	var listed struct {
		Result struct {
			Devices []struct {
				Hardware struct {
					UDID     string `json:"udid"`
					Platform string `json:"platform"`
					Reality  string `json:"reality"`
				} `json:"hardwareProperties"`
				Connection struct {
					Pairing string `json:"pairingState"`
				} `json:"connectionProperties"`
				Device struct {
					Name          string `json:"name"`
					IOS           string `json:"osVersionNumber"`
					DeveloperMode string `json:"developerModeStatus"`
				} `json:"deviceProperties"`
			} `json:"devices"`
		} `json:"result"`
	}
	if _, err := answerIn(&listed, func(file string) (string, error) {
		return devicectlRun(ctx, run, "list", "devices", "--json-output", file)
	}); err != nil {
		return nil, err
	}
	var phones []PhoneState
	for _, d := range listed.Result.Devices {
		if d.Hardware.Platform == "iOS" && d.Hardware.Reality != "simulated" && d.Hardware.UDID != "" {
			phones = append(phones, PhoneState{UDID: d.Hardware.UDID, Name: d.Device.Name, IOS: d.Device.IOS,
				Pairing: d.Connection.Pairing, DeveloperMode: d.Device.DeveloperMode})
		}
	}
	return phones, nil
}

// Locked says whether the phone is locked behind its code. A phone without a code is never said to be.
func Locked(ctx context.Context, run Runner, udid string) (bool, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	var state struct {
		Result struct {
			Locked *bool `json:"passcodeRequired"`
		} `json:"result"`
	}
	if err := devicectlAnswer(ctx, run, udid, "lockState", &state); err != nil {
		return false, err
	}
	if state.Result.Locked == nil {
		return false, errors.New("devicectl did not say whether the phone is locked")
	}
	return *state.Result.Locked, nil
}

// Place is where an app is on a phone: its folder, "" when it is not there, and its process, 0 when it does not run.
type Place struct {
	Folder string
	PID    int
}

// PlaceOf looks for the app of exactly this bundle id.
func PlaceOf(ctx context.Context, run Runner, udid, app string) (Place, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	folder, err := folderOf(ctx, udid, app, run)
	if errors.Is(err, errNotFound) {
		return Place{}, nil
	}
	if err != nil {
		return Place{}, err
	}
	pid, err := ProcessIn(ctx, run, udid, folder)
	return Place{Folder: folder, PID: pid}, err
}

// ProcessIn is the process of the app in that folder, 0 when it does not run.
func ProcessIn(ctx context.Context, run Runner, udid, folder string) (int, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	pid, err := processIn(ctx, udid, folder, run)
	if errors.Is(err, errNotFound) {
		return 0, nil
	}
	return pid, err
}

// Install puts the app in folder on the phone, over one of the same bundle id.
func Install(ctx context.Context, run Runner, udid, folder string) error {
	ctx, done := context.WithTimeout(ctx, installWithin)
	defer done()
	return refusable(func(file string) (string, error) {
		return devicectl(ctx, run, udid, "install", "app", "--json-output", file, folder)
	}, nil)
}

// Uninstall takes the app of exactly this bundle id off the phone.
func Uninstall(ctx context.Context, run Runner, udid, app string) error {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	return refusable(func(file string) (string, error) {
		return devicectl(ctx, run, udid, "uninstall", "app", "--json-output", file, app)
	}, nil)
}

// Launch starts the app with env, ends one of its own that runs already, and answers its process id. iOS writes env to the phone's log, and
// every account of this Mac can read a command line, so nothing secret belongs in it.
func Launch(ctx context.Context, run Runner, udid, app string, env map[string]string) (int, error) {
	ctx, done := context.WithTimeout(ctx, launchWithin)
	defer done()
	given, err := json.Marshal(env)
	if err != nil {
		return 0, err
	}
	var started struct {
		Result struct {
			Process struct {
				PID int `json:"processIdentifier"`
			} `json:"process"`
		} `json:"result"`
	}
	if err := refusable(func(file string) (string, error) {
		return devicectl(ctx, run, udid, "process", "launch", "--terminate-existing", "--environment-variables", string(given), "--json-output", file, app)
	}, &started); err != nil {
		return 0, err
	}
	if started.Result.Process.PID <= 1 {
		return 0, errors.New("the launch named no process")
	}
	return started.Result.Process.PID, nil
}

// App is an app on a phone.
type App struct {
	ID, Name string
	Folder   string // where it is on the phone
	Came     bool   // it came with the phone; else the person put it there
	Hidden   bool   // it has no icon
}

// Apps is every app on the phone. It is the person's own list: it is for the AI tool that person asked, and is neither kept nor printed.
func Apps(ctx context.Context, run Runner, udid string) ([]App, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	var installed struct {
		Result struct {
			Apps []struct {
				ID     string `json:"bundleIdentifier"`
				Name   string `json:"name"`
				Folder string `json:"url"`
				Came   bool   `json:"defaultApp"`
				Hidden bool   `json:"hidden"`
				Clip   bool   `json:"appClip"`
			} `json:"apps"`
		} `json:"result"`
	}
	if err := devicectlAnswer(ctx, run, udid, "apps", &installed, "--include-all-apps"); err != nil {
		return nil, err
	}
	if installed.Result.Apps == nil {
		return nil, errors.New("devicectl named no list of apps")
	}
	var apps []App
	for _, a := range installed.Result.Apps {
		apps = append(apps, App{ID: a.ID, Name: a.Name, Folder: onThePhone(a.Folder), Came: a.Came, Hidden: a.Hidden || a.Clip})
	}
	return apps, nil
}

// Open opens the app as its icon does: one that runs already comes to the front as it is. It answers its process, and the name of its program.
func Open(ctx context.Context, run Runner, udid, app string) (pid int, program string, err error) {
	ctx, done := context.WithTimeout(ctx, launchWithin)
	defer done()
	var opened struct {
		Result struct {
			Process struct {
				PID     int    `json:"processIdentifier"`
				Program string `json:"executable"`
			} `json:"process"`
		} `json:"result"`
	}
	if err := refusable(func(file string) (string, error) {
		return devicectl(ctx, run, udid, "process", "launch", "--json-output", file, app)
	}, &opened); err != nil {
		return 0, "", err
	}
	if opened.Result.Process.PID <= 1 {
		return 0, "", errors.New("the launch named no process")
	}
	return opened.Result.Process.PID, path.Base(onThePhone(opened.Result.Process.Program)), nil
}

// ── ONE PROGRAM'S CRASH REPORTS ──────────────────────────────────────────────────────────────────────────────────────

// crashLogs is the part of a phone devicectl reads them from.
const crashLogs = "systemCrashLogs"

// Reports is the names of the crash reports iOS keeps of one program, the newest last. ITS NAME IS IN THE QUESTION, so the answer holds no other
// program's: which apps of a person's crashed is nobody's to list.
func Reports(ctx context.Context, run Runner, udid, program string) ([]string, error) {
	if program == "" || strings.ContainsAny(program, "\"\\/") {
		return nil, errors.New("not a program's name")
	}
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	var kept struct {
		Result struct {
			Files []struct {
				Name string `json:"relativePath"`
			} `json:"files"`
		} `json:"result"`
	}
	if err := devicectlAnswer(ctx, run, udid, "files", &kept, "--domain-type", crashLogs, "--filter", `name BEGINSWITH "`+program+`-"`); err != nil {
		return nil, err
	}
	var names []string
	for _, f := range kept.Result.Files { // "Shop-2026-12-22-101112.ips", and not "Shop-Extension-2026-…"
		if when, ok := strings.CutPrefix(f.Name, program+"-"); ok && reportShape.MatchString(when) {
			names = append(names, f.Name)
		}
	}
	slices.Sort(names)
	return names, nil
}

var reportShape = regexp.MustCompile(`^\d{4}-\d\d-\d\d-\d{6}[.0-9]*\.ips$`)

// Report is one crash report that Reports named. It is read through a folder of this account's alone, which is gone when it returns.
func Report(ctx context.Context, run Runner, udid, name string) ([]byte, error) {
	ctx, done := context.WithTimeout(ctx, askWithin)
	defer done()
	folder, err := os.MkdirTemp("", "nth-agent-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(folder)
	file := filepath.Join(folder, "report")
	if _, err := devicectl(ctx, run, udid, "copy", "from", "--domain-type", crashLogs, "--source", name, "--destination", file); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

// End ends the process of the app of exactly this bundle id, and is done when it is gone. An app that does not run is ended already.
func End(ctx context.Context, run Runner, udid, app string) error {
	return end(ctx, run, udid, func() (int, error) {
		place, err := PlaceOf(ctx, run, udid, app)
		return place.PID, err
	})
}

// EndIn is End for the app in that folder, which may be any app and not a developer's alone.
func EndIn(ctx context.Context, run Runner, udid, folder string) error {
	return end(ctx, run, udid, func() (int, error) { return ProcessIn(ctx, run, udid, folder) })
}

// end ends the process that running names, until it names none.
func end(ctx context.Context, run Runner, udid string, running func() (int, error)) error {
	for {
		pid, err := running()
		if err != nil || pid == 0 {
			return err
		}
		asked, done := context.WithTimeout(ctx, askWithin)
		_, err = devicectl(asked, run, udid, "process", "terminate", "--pid", strconv.Itoa(pid))
		done()
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// Refused is a command the phone refused, with Apple's own codes for why, the outermost first. ITS CODES DECIDE, never its words, which are
// Apple's to change and to translate.
type Refused struct {
	Codes []Code
	err   error
}

// Code is one error of Apple's: whose it is, and its number there.
type Code struct {
	Domain string
	Number int
}

func (e *Refused) Error() string {
	if len(e.Codes) == 0 {
		return e.err.Error()
	}
	last := e.Codes[len(e.Codes)-1]
	return fmt.Sprintf("the phone refused it (%s %d)", last.Domain, last.Number)
}

func (e *Refused) Unwrap() error { return e.err }

// opening is iOS's own reason for not opening an app.
const opening = "FBSOpenApplicationErrorDomain"

// ForLock: the phone is locked, so iOS opens no app. Seen on a real iPhone.
func (e *Refused) ForLock() bool { return e.has(Code{opening, 7}) }

// ForTrust: iOS will not run what this developer signed. SEEN ON A REAL IPHONE with a developer the person had not trusted yet: a free Apple
// account's, 2026-12-22. An app whose signature is no good gives the same code, so it means the first only to somebody who knows that the
// signature is good.
func (e *Refused) ForTrust() bool { return e.has(Code{opening, 3}) }

func (e *Refused) has(code Code) bool {
	for _, one := range e.Codes {
		if one == code {
			return true
		}
	}
	return false
}

// refusable runs a command of devicectl's whose failure is worth reading, and reads its answer into into, unless that is nil.
func refusable(ask func(file string) (string, error), into any) error {
	var whole json.RawMessage
	_, err := answerIn(&whole, ask)
	if err != nil {
		var failed struct{ Error *appleError }
		_ = json.Unmarshal(whole, &failed)
		refused := &Refused{err: err}
		for e := failed.Error; e != nil && len(refused.Codes) < 10; e = e.Info.Under.Error {
			refused.Codes = append(refused.Codes, Code{e.Domain, e.Code})
		}
		return refused
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(whole, into)
}

type appleError struct {
	Domain string `json:"domain"`
	Code   int    `json:"code"`
	Info   struct {
		Under struct {
			Error *appleError `json:"error"`
		} `json:"NSUnderlyingError"`
	} `json:"userInfo"`
}
