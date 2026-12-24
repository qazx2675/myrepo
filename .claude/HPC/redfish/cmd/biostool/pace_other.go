//go:build !linux

package main

func paceListen() func() { return nil }
