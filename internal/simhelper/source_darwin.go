package simhelper

import (
	"embed"
	"errors"
	"io/fs"
	"syscall"

	"golang.org/x/sys/unix"
)

// carried is WebDriverAgent's source, in the programs for a Mac alone.
//
//go:embed WebDriverAgent
var carried embed.FS

func source() fs.FS {
	inside, err := fs.Sub(carried, "WebDriverAgent")
	if err != nil {
		panic(err) // the name is the one embedded above
	}
	return inside
}

// processor is the Mac's own, also when this program runs translated.
func processor() string {
	if arm, err := unix.SysctlUint32("hw.optional.arm64"); err == nil && arm == 1 {
		return "arm64"
	}
	return "x86_64"
}

// alive: an app of a simulator is a process of this Mac. One that may not be signalled is there too.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
