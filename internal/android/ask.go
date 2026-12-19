package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
)

// ── ONE adb COMMAND, WITH AN INPUT AND AN ANSWER THAT IS NOT TEXT ────────────────────────────────────────────────────
//
// AdbRunner reads adb's two outputs as one text, up to MaxAnswerBytes. `nth-agent mcp` needs three things it does not give: a
// picture of the screen (bytes, and more than a mebibyte of them), an answer without adb's complaints mixed in, and a value
// handed to the phone on standard input, so that what a person types is never an argument another account can read in the
// process list. Ask is those three, behind the SAME guard (runAdbGuarded): adb's server is asked whose it is before and
// after, and another account's is never used. It is not a second way to reach a phone.

// Question is one adb command.
type Question struct {
	Args  []string
	Input string // what adb reads on standard input; "" is an empty input
	Max   int    // the most the answer may hold; 0 = MaxAnswerBytes
}

// Asker runs one Question. THE SEAM of everything `nth-agent mcp` does to a phone.
type Asker func(ctx context.Context, q Question) ([]byte, error)

// Ask is the production Asker.
func Ask(ctx context.Context, q Question) ([]byte, error) { return askGuarded(ctx, ServerGuard{}, q) }

// NewGuardedAsker is Ask with the kernel's answers about adb's server replaced (ServerGuard) — A TEST SEAM.
func NewGuardedAsker(guard ServerGuard) Asker {
	return func(ctx context.Context, q Question) ([]byte, error) { return askGuarded(ctx, guard, q) }
}

func askGuarded(ctx context.Context, guard ServerGuard, q Question) ([]byte, error) {
	out, err := runAdbGuarded(ctx, guard, func(ctx context.Context, args ...string) (string, error) {
		return execAdbWith(ctx, q.Input, q.Max, args...)
	}, q.Args...)
	if err != nil && ctx.Err() != nil { // adb was stopped for the time it took, and "signal: killed" says nothing of that
		err = ctx.Err()
	}
	return []byte(out), err
}

func execAdbWith(ctx context.Context, input string, limit int, args ...string) (string, error) {
	if limit <= 0 {
		limit = MaxAnswerBytes
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(ctx, Program(), args...)
	cmd.WaitDelay = 2 * time.Second // a child of adb's that keeps the pipe open does not keep the agent waiting
	answer, complaint := NewBoundedOutput(limit, stop), NewBoundedOutput(64<<10, nil)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewBufferString(input), answer, complaint
	err := cmd.Run()
	if answer.Over() {
		return "", fmt.Errorf("the phone answered with more than %d MiB, so its answer was not used", max(1, limit>>20))
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", err
		}
		if said := strings.TrimSpace(complaint.String()); said != "" {
			return answer.String(), errors.New(said)
		}
		return answer.String(), err
	}
	return answer.String(), nil
}

// ServerRefusal is err as a person reads it, when err is about whose adb server this is; ok is false for any other error.
func ServerRefusal(err error, system string) (reason, remedy string, ok bool) {
	if !isServerRefused(err) {
		return "", "", false
	}
	reason, remedy = serverRefusal(err, system)
	return reason, remedy, true
}

// StillOffered says whether serial is still a device this agent offers, with ONE adb command: it is in adb's list, ready, on
// this computer's cable or an emulator this account runs (or OfferUncabled is set). It is Outcome's own rule without the
// facts Outcome reads about each phone, for a caller that asks before every action.
func (p Probe) StillOffered(ctx context.Context, serial string) (bool, error) {
	out, err := p.Run(ctx, "devices", "-l")
	if err != nil {
		return false, err
	}
	offerable, unusable, uncabled := parse(out)
	offerable, _ = p.emulatorsThisAccountRuns(offerable, unusable)
	if p.OfferUncabled {
		for _, d := range uncabled {
			offerable = append(offerable, inventory.Offerable{ID: d.ID})
		}
	}
	for _, d := range offerable {
		if d.ID == serial {
			return true, nil
		}
	}
	return false, nil
}
