package wda

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ── ENDING AN IDLE WEBDRIVERAGENT FROM OUTSIDE ───────────────────────────────────────────────────────────────
//
// Asked to end itself, WebDriverAgent crashes as it goes, and iOS writes a crash report on the person's phone: five stops
// of five on a real iPhone (2026-12-21). Ended from outside it wrote none. Apple's devicectl does that over the cable, with
// no tunnel of ours and nothing to install: it comes with Xcode 15 and speaks to iOS 17 and later. For an older phone, or a
// Mac without it, WebDriverAgent is asked to end itself, as before (Shutdown).
//
// IT ENDS ONE PROCESS: the program of the app whose bundle id is exactly the one this machine declared. The phone names each
// app's folder and each process's program, and a folder belongs to one app. When that gives no process, or more than one,
// nothing is ended and nothing is guessed.

// ErrNotIdle is a stop that did nothing, because WebDriverAgent was not idle any more when it was looked at again.
var ErrNotIdle = errors.New("WebDriverAgent is not idle any more")

// errNotFound is a stop that did nothing, because devicectl answered and the declared WebDriverAgent was not in its answer.
var errNotFound = errors.New("the WebDriverAgent this machine declared was not found on the phone, so nothing was ended")

// endWithin bounds all of devicectl's part of one stop. The heartbeat waits for it: one is due every 10 seconds, and the farm
// takes a machine that is silent for 30 for gone. On the cable the three calls took less than a second.
var endWithin = 5 * time.Second

// EndIdle ends the declared WebDriverAgent on a phone, which was idle a moment ago. look asks it about itself again, right
// before anything is ended: a session may have begun since, and it is left alone unless it says it is still idle. ask is the
// way without devicectl: it asks WebDriverAgent to end itself.
func EndIdle(ctx context.Context, udid, declared string, run Runner, look func() RunnerState, ask func() error) error {
	if declared == "" {
		return errNotFound
	}
	within, cancel := context.WithTimeout(ctx, endWithin)
	defer cancel()
	pid, err := processOf(within, udid, runnerApp(declared), run)
	if errors.Is(err, errNotFound) {
		return err
	}
	if look() != RunnerIdle {
		return ErrNotIdle
	}
	if err == nil {
		if _, err = devicectl(within, run, udid, "process", "terminate", "--pid", strconv.Itoa(pid)); err == nil {
			return nil
		}
		if look() != RunnerIdle { // it took the time it was given, or it did end it and could not say so
			return ErrNotIdle
		}
	}
	return ask()
}

// runnerApp is the bundle id of the app a declared WebDriverAgent is on the phone as: Xcode adds the suffix.
func runnerApp(declared string) string {
	const suffix = ".xctrunner"
	return strings.TrimSuffix(declared, suffix) + suffix
}

// processOf is the one process that runs app's program on the phone.
func processOf(ctx context.Context, udid, app string, run Runner) (int, error) {
	folder, err := folderOf(ctx, udid, app, run)
	if err != nil {
		return 0, err
	}
	return processIn(ctx, udid, folder, run)
}

// folderOf is the folder of the one app on the phone whose bundle id is exactly app. It is looked for among the apps a developer put there.
func folderOf(ctx context.Context, udid, app string, run Runner) (string, error) {
	var installed struct {
		Result struct {
			Apps []struct {
				ID     string `json:"bundleIdentifier"`
				Folder string `json:"url"`
			} `json:"apps"`
		} `json:"result"`
	}
	if err := devicectlAnswer(ctx, run, udid, "apps", &installed); err != nil {
		return "", err
	}
	if installed.Result.Apps == nil {
		return "", errors.New("devicectl named no list of apps")
	}
	folder := ""
	for _, one := range installed.Result.Apps {
		if one.ID == app {
			folder = onThePhone(one.Folder)
		}
	}
	if !strings.HasSuffix(folder, ".app") {
		return "", errNotFound
	}
	return folder, nil
}

// processIn is the one process whose program lies in an app's folder.
func processIn(ctx context.Context, udid, folder string, run Runner) (int, error) {
	var running struct {
		Result struct {
			Processes []struct {
				PID     int    `json:"processIdentifier"`
				Program string `json:"executable"`
			} `json:"runningProcesses"`
		} `json:"result"`
	}
	if err := devicectlAnswer(ctx, run, udid, "processes", &running); err != nil {
		return 0, err
	}
	if running.Result.Processes == nil {
		return 0, errors.New("devicectl named no list of processes")
	}
	found := 0
	for _, one := range running.Result.Processes {
		if one.PID <= 0 || path.Dir(onThePhone(one.Program)) != folder { // a program deeper in the folder is another one
			continue
		}
		if found != 0 {
			return 0, errNotFound
		}
		found = one.PID
	}
	if found == 0 {
		return 0, errNotFound
	}
	return found, nil
}

// onThePhone is a file:// address of devicectl's as a path. /var is a link to /private/var on iOS, and either may be named.
func onThePhone(address string) string {
	if parsed, err := url.Parse(address); err == nil && parsed.Scheme == "file" {
		address = parsed.Path
	}
	if address == "" {
		return ""
	}
	return strings.TrimPrefix(path.Clean(address), "/private")
}

// devicectlAnswer reads one list of the phone's. devicectl's words are for people; its answer for programs goes to a file.
func devicectlAnswer(ctx context.Context, run Runner, udid, list string, into any, more ...string) error {
	_, err := answerIn(into, func(file string) (string, error) {
		return devicectl(ctx, run, udid, "info", list, append(more, "--json-output", file)...)
	})
	return err
}

// answerIn gives ask a file for devicectl's answer, and reads it from there. A command that failed says why in the same file.
func answerIn(into any, ask func(file string) (string, error)) (string, error) {
	folder, err := os.MkdirTemp("", "nth-agent-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(folder)
	file := filepath.Join(folder, "answer.json")
	said, asked := ask(file)
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if asked != nil {
		err = asked
	}
	return said, err
}

func devicectl(ctx context.Context, run Runner, udid, group, command string, args ...string) (string, error) {
	return devicectlRun(ctx, run, append([]string{"device", group, command, "--device", udid}, args...)...)
}

func devicectlRun(ctx context.Context, run Runner, args ...string) (string, error) {
	said, code, err := run(ctx, "xcrun", append([]string{"devicectl"}, args...)...)
	if err == nil && code != 0 {
		err = fmt.Errorf("devicectl ended with %d", code)
	}
	return said, err
}
