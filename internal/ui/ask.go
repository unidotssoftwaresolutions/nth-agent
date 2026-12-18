package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// ErrNoAnswer is an input that ended before a line was typed.
var ErrNoAnswer = errors.New("nothing was typed")

// AtTerminal says whether a person can be asked: what they type and what they read are both a terminal.
func AtTerminal(in io.Reader, out io.Writer) bool {
	typed, isFile := in.(*os.File)
	if !isFile || !readsKeys(typed) {
		return false
	}
	if console, ok := out.(*Console); ok {
		return console.Mode().Terminal
	}
	screen, isFile := out.(*os.File)
	if !isFile {
		return false
	}
	_, isTerminal := TerminalWidth(screen)
	return isTerminal
}

// ReadLine reads one line, a byte at a time: what is typed after it is left for whoever asks next.
func ReadLine(in io.Reader) (string, error) {
	var line []byte
	one := make([]byte, 1)
	for {
		n, err := in.Read(one)
		if n == 1 {
			switch one[0] {
			case '\n', '\r':
				return string(line), nil
			case 0x04: // Ctrl-D, where the terminal passes it on
				return "", ErrNoAnswer
			case 0x08, 0x7f: // backspace: the terminal is not editing the line while it is hidden
				if len(line) > 0 {
					line = line[:len(line)-1]
				}
			case 0x15: // Ctrl-U
				line = line[:0]
			default:
				line = append(line, one[0])
			}
		}
		if err != nil {
			if len(line) > 0 && errors.Is(err, io.EOF) {
				return string(line), nil
			}
			if errors.Is(err, io.EOF) {
				return "", ErrNoAnswer
			}
			return "", err
		}
	}
}

// AskSecret asks for a value and reads it WITHOUT SHOWING IT: the terminal's echo is off from the question to the Enter,
// and is put back on every way out, a signal included. The value is returned and nothing else is done with it.
func AskSecret(in *os.File, out io.Writer, question string) (string, error) {
	restore, err := hideKeys(in)
	if err != nil {
		return "", fmt.Errorf("this terminal's echo cannot be turned off: %w", err)
	}
	stopped := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case s := <-stopped:
			restore()
			fmt.Fprintln(out)
			leave(exitCodeOf(s))
		case <-done:
		}
	}()
	defer func() {
		signal.Stop(stopped)
		close(done)
		restore()
		fmt.Fprintln(out) // the Enter was not shown either
	}()
	fmt.Fprint(out, question)
	value, err := ReadLine(in)
	return strings.TrimSpace(value), err
}

// leave ends the program after a signal at the question — A TEST SEAM.
var leave = os.Exit

func exitCodeOf(s os.Signal) int {
	switch s {
	case syscall.SIGTERM:
		return 143
	case syscall.SIGHUP:
		return 129
	}
	return 130
}
