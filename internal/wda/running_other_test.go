//go:build !darwin && !linux

package wda_test

func running(int) bool { return false }
