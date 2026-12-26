// inject.go - puts the picked command on the shell command line. It is not run: the operator presses Enter.
//
// Inside gosh (GOSH_PID set): the command goes to $GOSH_RUN (or /tmp)/gosh_pick_<uid>_<gosh pid> and gosh puts it in its
// line editor at the next prompt (the cursor at the front for pasted text). Outside gosh: TIOCSTI pushes the
// letters into the terminal input, so csh/tcsh/bash read them as typed. Nothing in the shell changes.
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// putOnCommandLine returns a note for the operator ("" when none) or an error when it could not.
func putOnCommandLine(tty *os.File, text string, cursorFront bool) (string, error) {
	text = strings.ReplaceAll(text, "\n", " ")
	if pid := os.Getenv("GOSH_PID"); pid != "" && os.Getenv("GOSH_ACTIVE") == "1" {
		if err := writeGoshPick(pid, text, cursorFront); err == nil {
			return "", nil
		}
	}
	if err := stuff(tty, text); err != nil {
		return "", err
	}
	if cursorFront {
		if lineEditorShell() {
			_ = stuff(tty, "\x01") // Ctrl+A: 줄 맨 앞으로 (tcsh·bash)
		} else {
			return "cmdpick: 커서를 맨 앞으로 옮기지 못했습니다. 줄 맨 앞에 입력 명령을 쓰십시오", nil
		}
	}
	return "", nil
}

// goshPickPath is where gosh looks for a picked command.
func goshPickPath(pid string) string {
	dir := os.Getenv("GOSH_RUN") // gosh 1.25 부터 자리를 알려 준다. 없으면(예전 gosh) /tmp
	if !filepath.IsAbs(dir) || syscall.Access(dir, 2|1) != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "gosh_pick_"+strconv.Itoa(os.Getuid())+"_"+pid)
}

// writeGoshPick writes "front"|"end" on the first line and the command on the second, with mode 0600.
// An old file is removed first and the new one is made with O_EXCL, so a link from someone else is not followed.
func writeGoshPick(pid, text string, front bool) error {
	if strings.ContainsAny(pid, "/.") {
		return errors.New("bad GOSH_PID")
	}
	p := goshPickPath(pid)
	_ = os.Remove(p)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	where := "end"
	if front {
		where = "front"
	}
	_, err = f.WriteString(where + "\n" + text + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(p)
	}
	return err
}

// lineEditorShell reports if the parent shell has a line editor where Ctrl+A goes to the front.
func lineEditorShell() bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(os.Getppid()) + "/comm")
	if err != nil {
		return false
	}
	switch strings.TrimPrefix(strings.TrimSpace(string(b)), "-") {
	case "tcsh", "bash", "zsh", "ksh":
		return true
	}
	return false
}
