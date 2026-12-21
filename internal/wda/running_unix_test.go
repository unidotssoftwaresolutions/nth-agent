//go:build darwin || linux

package wda_test

import "syscall"

func running(pid int) bool { return syscall.Kill(pid, 0) == nil }
