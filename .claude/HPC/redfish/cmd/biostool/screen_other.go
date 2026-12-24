//go:build !linux

package main

import "errors"

func relayScreen(string, []string) (int, error) {
	return 0, errors.New("리눅스에서만 됩니다")
}

func probeScreen() string { return "" }

func startWindow(string, ...string) error { return errors.New("리눅스에서만 됩니다") }
