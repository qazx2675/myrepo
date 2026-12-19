// capture.go - runs one command through pipes, without a terminal, and cleans the output for the display.
package main

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Capture limits. Variables only because the tests make them smaller.
var (
	captureTimeout = 60 * time.Second
	captureMax     = 5 << 20 // bytes of standard output
)

const stderrMax = 256 << 10

// sshArgs returns the ssh options and the host. The command is the next argument.
// "--" stops ssh from reading a command that starts with '-' as an option.
func sshArgs(host string) ([]string, error) {
	switch {
	case host == "":
		return nil, errors.New("서버 이름이 비어 있습니다")
	case host[0] == '-':
		return nil, errors.New("서버 이름은 '-'로 시작할 수 없습니다: " + host)
	case strings.IndexFunc(host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
		return nil, errors.New("서버 이름에 공백이나 제어 문자를 쓸 수 없습니다")
	}
	return []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
		"-o", "StrictHostKeyChecking=accept-new", "--", host}, nil
}

// runCapture runs command with bash on this server (target "") or through ssh on target.
// If the command does not start, ExitCode is -1 and Stderr has the reason. A signal gives 128 + its number.
// After a cancel of ctx the result has the output so far; the caller checks ctx.Err().
func runCapture(ctx context.Context, target, command string) Capture {
	c := Capture{Target: target, Command: command, ExitCode: -1}
	if ctx.Err() != nil {
		c.Stderr = "명령을 취소했습니다"
		return c
	}
	cmd := exec.Command("bash", "-c", command)
	if target != "" {
		args, err := sshArgs(target)
		if err != nil {
			c.Stderr = err.Error()
			return c
		}
		cmd = exec.Command("ssh", append(args, command)...)
	}
	// cmd.Stdin stays nil: the command reads /dev/null.
	setGroup(cmd)
	stdout, err1 := cmd.StdoutPipe()
	stderr, err2 := cmd.StderrPipe()
	if err1 != nil || err2 != nil {
		c.Stderr = "명령을 시작하지 못했습니다"
		return c
	}
	if err := cmd.Start(); err != nil {
		c.Stderr = "명령을 시작하지 못했습니다: " + err.Error()
		return c
	}

	var errText []byte
	full := make(chan struct{}) // standard output passed the limit
	done := make(chan struct{}) // both pipes are at their end
	go func() {
		defer close(done)
		errDone := make(chan struct{})
		go func() {
			defer close(errDone)
			errText, _ = io.ReadAll(io.LimitReader(stderr, stderrMax))
			_, _ = io.Copy(io.Discard, stderr)
		}()
		c.Raw, _ = io.ReadAll(io.LimitReader(stdout, int64(captureMax)+1))
		if len(c.Raw) > captureMax {
			c.Raw = c.Raw[:captureMax]
			c.Truncated = true
			close(full)
			_, _ = io.Copy(io.Discard, stdout)
		}
		<-errDone
	}()

	// Like a real pipeline, wait for the end of the pipes and not only for the first process.
	timer := time.NewTimer(captureTimeout)
	defer timer.Stop()
	timedOut := false
	select {
	case <-done:
	case <-full:
		killGroup(cmd)
	case <-ctx.Done():
		killGroup(cmd)
	case <-timer.C:
		timedOut = true
		killGroup(cmd)
	}
	select { // a process that left the group can keep the pipes open: Wait then closes them
	case <-done:
	case <-time.After(2 * time.Second):
	}
	// The pipes can close before the process ends, so the limits still apply to Wait.
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var err error
	select {
	case err = <-waited:
	case <-ctx.Done():
		killGroup(cmd)
		err = <-waited
	case <-timer.C:
		timedOut = true
		killGroup(cmd)
		err = <-waited
	}
	<-done

	c.TimedOut = timedOut
	c.ExitCode = exitCode(err)
	c.Stderr = string(errText)
	c.Lines = splitLines(c.Raw)
	return c
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return -1
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return ee.ExitCode()
}

// splitLines keeps the line numbers of raw: Lines[i] is record i+1 for awk and sed.
func splitLines(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for i, l := range lines {
		lines[i] = cleanLine(l)
	}
	return lines
}

// cleanLine removes terminal sequences, CR and control characters. Tabs and invalid UTF-8 bytes stay.
func cleanLine(raw string) string {
	var sb strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] == 0x1b {
			i += escLen(raw[i:])
			continue
		}
		r, n := utf8.DecodeRuneInString(raw[i:])
		if bad := r == utf8.RuneError && n == 1; bad || r == '\t' || !isControl(r) {
			sb.WriteString(raw[i : i+n])
		}
		i += n
	}
	return sb.String()
}

// escLen returns the length of the terminal sequence at the start of s (s[0] is ESC).
func escLen(s string) int {
	if len(s) == 1 {
		return 1
	}
	i := 2
	switch c := s[1]; {
	case c == '[': // CSI: parameters, then a final byte
		for i < len(s) && s[i] >= 0x20 && s[i] < 0x40 {
			i++
		}
		if i < len(s) && s[i] >= 0x40 && s[i] < 0x7f {
			i++
		}
		return i
	case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_': // string up to BEL or ESC \
		for ; i < len(s); i++ {
			if s[i] == 7 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return i
	case c >= 0x20 && c < 0x30: // for example ESC ( B
		for i < len(s) && s[i] >= 0x20 && s[i] < 0x30 {
			i++
		}
		if i < len(s) && s[i] >= 0x30 && s[i] < 0x7f {
			i++
		}
		return i
	case c >= 0x30 && c < 0x7f:
		return 2
	}
	return 1
}
