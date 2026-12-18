//go:build darwin || linux

package ui

import (
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

func readsKeys(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), getTermios)
	return err == nil
}

// hideKeys turns the terminal's echo off, and its line editing with it: an edited line is cut at 1,024 bytes on a Mac.
// Ctrl-C still arrives as a signal. The returned func puts the terminal back as it was, once.
func hideKeys(f *os.File) (restore func(), err error) {
	fd := int(f.Fd())
	was, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return nil, err
	}
	hidden := *was
	hidden.Lflag &^= unix.ECHO | unix.ICANON
	hidden.Lflag |= unix.ISIG
	hidden.Iflag |= unix.ICRNL
	hidden.Cc[unix.VMIN], hidden.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, setTermios, &hidden); err != nil {
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { _ = unix.IoctlSetTermios(fd, setTermios, was) }) }, nil
}
