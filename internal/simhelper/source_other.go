//go:build !darwin

package simhelper

import "io/fs"

// Only a Mac runs simulators: every call answers ErrNeedsAMac before it reaches one of these.

func source() fs.FS     { return nil }
func processor() string { return "" }
func alive(int) bool    { return false }
