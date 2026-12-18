//go:build !darwin && !linux && !windows

package ui

import (
	"errors"
	"os"
)

func readsKeys(*os.File) bool { return false }

func hideKeys(*os.File) (func(), error) { return nil, errors.New("not on this system") }
