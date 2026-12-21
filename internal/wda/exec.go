package wda

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"time"
)

// Exec runs one of Apple's short tools for an answer, and is over when ctx is: the program is killed then, and with it every
// program it started (endTogether). Its output and its complaints are kept together. xcodebuild is not run this way: a build
// ends its own children when it is asked to.
func Exec(ctx context.Context, name string, args ...string) (string, int, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	endTogether(cmd)
	cmd.WaitDelay = time.Second // a child that got away and keeps the pipe open does not keep the agent waiting
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	err := cmd.Run()
	return said.String(), cmd.ProcessState.ExitCode(), err
}

// ExecWith is Exec for a longer piece of work, with env as all the environment the program is given. A program whose time is over is asked
// to end first, as xcodebuild wants to be, and three seconds later it is ended, with every program it started.
func ExecWith(env []string) Runner {
	return func(ctx context.Context, name string, args ...string) (string, int, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = env
		endAfterAsking := askTogether(cmd)
		cmd.WaitDelay = 3 * time.Second
		var said bytes.Buffer
		cmd.Stdout, cmd.Stderr = &said, &said
		err := cmd.Run()
		if ctx.Err() != nil {
			endAfterAsking()
		} else if errors.Is(err, exec.ErrWaitDelay) {
			err = nil // it did its work, and a program it left running still holds its output
		}
		return said.String(), cmd.ProcessState.ExitCode(), err
	}
}
