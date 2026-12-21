package wda

import (
	"bytes"
	"context"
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
