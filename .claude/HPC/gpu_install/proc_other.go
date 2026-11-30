//go:build !linux

package main

import "os/exec"

// 실제 실행은 linux 에서만 한다. 다른 OS 는 빌드·단위 테스트용이다.
func detach(c *exec.Cmd) {}

func killGroup(c *exec.Cmd) { c.Process.Kill() }
