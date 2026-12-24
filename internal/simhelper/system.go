package simhelper

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/ios"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

// system is what the helper asks of the computer. THE TEST SEAM: a test gives a stand-in, so none needs a simulator.
type system struct {
	goos     string
	arch     string // the processor a simulator of this Mac runs: "arm64" or "x86_64"
	source   fs.FS  // WebDriverAgent's source
	patience time.Duration
	xcode    func(context.Context) (xcode, error)
	run      func(ctx context.Context, env []string, program string, args ...string) ([]byte, error)
	// read is run for an answer that is read: without the remarks a tool makes beside it.
	read  func(ctx context.Context, env []string, program string, args ...string) ([]byte, error)
	alive func(pid int) bool

	// What a real iPhone needs besides (phone.go).
	iPhones func(ctx context.Context) []ios.Device // those on this Mac's cable
	tool    func(env []string) wda.Runner          // a tool of Apple's, whose children end with it
	teams   func(ctx context.Context) ([]ios.Team, error)
	profile func(ctx context.Context, file string) (ios.Profile, error)
	forward func(udid string, port uint16) (base string, stop func(), err error)
	cabled  func(udid string) (bool, error) // is it on the cable? devicectl would also reach it over Wi-Fi
	now     func() time.Time
	// developerMode asks the iPhone itself, over its cable.
	developerMode func(ctx context.Context, udid string) (on bool, err error)
}

func thisComputer() system {
	return system{goos: runtime.GOOS, arch: processor(), source: source(), patience: startPatience,
		xcode: xcodeHere, run: run, read: read, alive: alive,
		iPhones: iPhonesHere, tool: wda.ExecWith, teams: ios.Teams, profile: ios.ReadProfile, forward: ios.HoldForward, cabled: ios.OnTheCable, now: time.Now,
		developerMode: ios.DeveloperModeOf}
}

// run runs one of Apple's tools with env alone, and answers all it printed. A tool that fails is named by its last words.
func run(ctx context.Context, env []string, program string, args ...string) ([]byte, error) {
	var said bytes.Buffer
	err := runInto(ctx, &said, &said, env, program, args...)
	return said.Bytes(), err
}

func read(ctx context.Context, env []string, program string, args ...string) ([]byte, error) {
	var said, remarks bytes.Buffer
	err := runInto(ctx, &said, &remarks, env, program, args...)
	return said.Bytes(), err
}

func runInto(ctx context.Context, said, remarks *bytes.Buffer, env []string, program string, args ...string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = env
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) } // xcodebuild ends its own children when asked
	cmd.WaitDelay = 3 * time.Second                                       // then it is killed
	cmd.Stdout, cmd.Stderr = said, remarks
	err := cmd.Run()
	if words := strings.TrimSpace(remarks.String()); err != nil && words != "" {
		err = errors.New(words[strings.LastIndexByte(words, '\n')+1:])
	}
	return err
}

func xcodeHere(ctx context.Context) (xcode, error) {
	selected, _ := run(ctx, []string{"PATH=/usr/bin:/bin"}, "/usr/bin/xcode-select", "-p")
	if ctx.Err() != nil {
		return xcode{}, ctx.Err()
	}
	installed, _ := filepath.Glob("/Applications/Xcode*.app/Contents/Developer")
	return findXcode(strings.TrimSpace(string(selected)), installed)
}
