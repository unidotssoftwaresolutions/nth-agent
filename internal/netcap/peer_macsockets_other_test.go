//go:build !darwin

package netcap

import "testing"

func assertHeld(*testing.T, int) {}
