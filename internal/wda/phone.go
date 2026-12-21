package wda

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// ── ONE APP ON A REAL IPHONE, FROM OUTSIDE ───────────────────────────────────────────────────────────────────────────
//
// What Apple's devicectl does for the helper app on an iPhone (internal/simhelper): put it there, start it, find its process, end it, take it
// off. Each call names ONE phone by its UDID and ONE app by its whole bundle id. Nothing is chosen by a name or by a part of one, and no list
// of the phone's apps or processes leaves this package.

const (
	// askWithin bounds one short question or command. On the cable each took less than a second.
	askWithin = 30 * time.Second
	// launchWithin is longer: devicectl itself waits 10 seconds before it says that a phone is locked.
	launchWithin = 45 * time.Second
	// installWithin is for the app's few megabytes, and for a phone that Xcode has to get ready first.
	installWithin = 2 * time.Minute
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

// End ends the process of the app of exactly this bundle id, and is done when it is gone. An app that does not run is ended already.
func End(ctx context.Context, run Runner, udid, app string) error {
	for {
		place, err := PlaceOf(ctx, run, udid, app)
		if err != nil || place.PID == 0 {
			return err
		}
		asked, done := context.WithTimeout(ctx, askWithin)
		_, err = devicectl(asked, run, udid, "process", "terminate", "--pid", strconv.Itoa(place.PID))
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

// ForTrust: iOS will not run what this developer signed. That is an app whose signature is no good, or whose developer the person has not
// trusted yet, so it means the second only to somebody who knows that the signature is good.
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
