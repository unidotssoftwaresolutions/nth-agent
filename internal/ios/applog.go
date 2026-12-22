package ios

import (
	"context"
	"errors"
	"fmt"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/ostrace"
)

// Line is one line of a process's log.
type Line struct {
	At                  time.Time
	Wrong               string // "error" or "fault", "" for any other: iOS has no warning
	Subsystem, Category string // who wrote it, as the program named itself
	Words               string
}

// ErrNoCable is a phone that is not on this computer's cable, whatever else it could be reached over.
var ErrNoCable = errors.New("the iPhone is not on the cable")

// OnTheCable says whether a phone is on the cable. usbmuxd answers at once, and the phone itself is not asked.
func OnTheCable(udid string) (bool, error) {
	list, err := goios.ListDevices()
	if err != nil {
		return false, fmt.Errorf("usbmuxd could not be asked: %w", err)
	}
	for _, entry := range list.DeviceList {
		if entry.Properties.SerialNumber == udid && IsCabled(entry.Properties.ConnectionType) {
			return true, nil
		}
	}
	return false, nil
}

// ListenTo gives each line one process writes to the phone's log from now on, until ctx ends or the phone is gone. A PHONE'S LOG IS READ LIVE OR
// NOT AT ALL without a tunnel, which needs a program that runs as root. THE PROCESS IS ASKED FOR BY ITS NUMBER, so the phone sends no other one's
// lines, and each is held to it again. It is asked for no more than the simulators' log shows: no debugging lines, which iOS writes only while
// somebody listens.
func ListenTo(ctx context.Context, udid string, pid int, each func(Line)) error {
	device, err := deviceOnTheCable(udid)
	if err != nil {
		return err
	}
	if !IsCabled(device.Properties.ConnectionType) {
		return ErrNoCable
	}
	if pid <= 1 { // a number go-ios would take for every process there is
		return errors.New("not an app's process")
	}
	log, err := ostrace.New(device, pid, ostrace.MessageFilterLogMessage, 0)
	if err != nil {
		return err
	}
	ended := context.AfterFunc(ctx, func() { _ = log.Close() }) // which is what ends the read below
	defer func() {
		if ended() {
			_ = log.Close()
		}
	}()
	for {
		e, err := log.ReadEntry()
		if err != nil {
			return errors.Join(ctx.Err(), err)
		}
		if int(e.PID) != pid {
			continue
		}
		line := Line{At: e.Timestamp, Words: e.Message}
		switch e.Level {
		case ostrace.LogLevelError:
			line.Wrong = "error"
		case ostrace.LogLevelFault:
			line.Wrong = "fault"
		}
		if e.Label != nil {
			line.Subsystem, line.Category = e.Label.Subsystem, e.Label.Category
		}
		each(line)
	}
}
