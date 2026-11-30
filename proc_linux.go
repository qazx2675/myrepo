package main

import (
	"os/exec"
	"syscall"
)

// detach 는 터미널의 Ctrl+C 가 c 에 바로 가지 않게 별도 프로세스 그룹으로 만든다.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup 은 c 의 프로세스 그룹을 끝낸다.
func killGroup(c *exec.Cmd) { syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
