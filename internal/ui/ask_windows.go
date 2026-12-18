package ui

import (
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

func readsKeys(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

// hideKeys turns the console's echo off, and its line editing with it. Ctrl-C still arrives as a signal. The returned func
// puts the console back as it was, once.
func hideKeys(f *os.File) (restore func(), err error) {
	handle := windows.Handle(f.Fd())
	var was uint32
	if err := windows.GetConsoleMode(handle, &was); err != nil {
		return nil, err
	}
	hidden := was&^(windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT) | windows.ENABLE_PROCESSED_INPUT
	if err := windows.SetConsoleMode(handle, hidden); err != nil {
		return nil, err
	}
	var once sync.Once
	return func() { once.Do(func() { _ = windows.SetConsoleMode(handle, was) }) }, nil
}
