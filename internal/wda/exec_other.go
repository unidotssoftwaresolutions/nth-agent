//go:build !darwin && !linux

package wda

import "os/exec"

// endTogether has nothing to do here: Apple's tools run on a Mac.
func endTogether(*exec.Cmd) {}

func askTogether(*exec.Cmd) (end func()) { return func() {} }
