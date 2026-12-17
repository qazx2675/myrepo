package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ErrUnsafePath is returned by WriteCd for a path that the shell hook must not source.
var ErrUnsafePath = errors.New("path has an unsafe character")

// WriteCd writes the one line `cd "<path>"` to cdFile (mode 0600, same as umask 077).
// Like the old mn it refuses a path with " ` $ \ or a newline, and it does not
// check that the folder exists.
func WriteCd(cdFile, path string) error {
	if strings.ContainsAny(path, "\"`$\\\n") {
		return ErrUnsafePath
	}
	if cdFile == "" {
		return errors.New("no cd file")
	}
	f, err := os.OpenFile(cdFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(f, "cd \""+path+"\"\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// MoveMessage is the text that the old mn prints after a move (without color and newline).
func MoveMessage(path string) string { return "이동: " + path }

// hookHint says how to get mn in the current shell: the hook made by `install.sh --dir`
// next to the binary (NFS or a user folder), else the system hook of install.sh (root).
func hookHint(dir string) string {
	if dir != "" && fileExists(filepath.Join(dir, "mn.csh")) {
		return "source " + filepath.Join(dir, "mn.csh") + " (bash 는 " + filepath.Join(dir, "mn.bash") + ", ~/.cshrc 에 넣으면 로그인할 때마다)"
	}
	return "sudo ./install.sh 후 다시 로그인하거나 source /etc/profile.d/mn.csh (bash 는 mn.sh)"
}

// directShell handles a move when toolhub_os8 was started directly (./toolhub_os8), not through
// mn / mnc: a program cannot change the folder of the shell that started it, and no hook sources
// ~/.mn_cd. On a terminal it opens the user's $SHELL in the chosen folder (exit returns).
// MN_NO_SUBSHELL=1 turns it off. Not a terminal (pipe, script): nothing, as before.
func directShell(a *App, errw io.Writer, p string) {
	if !a.Direct || os.Getenv("MN_NO_SUBSHELL") != "" {
		return
	}
	so, ok := a.Out.(*os.File)
	if !ok || !isTerminal(os.Stdin) || !isTerminal(so) {
		return
	}
	fmt.Fprintf(errw, "※ mn 명령(셸 훅) 없이 실행해 지금 셸은 이동할 수 없습니다. %s 에서 새 셸을 엽니다. exit 하면 원래 셸과 폴더로 돌아갑니다.\n", p)
	fmt.Fprintln(errw, "  mn 으로 쓰려면: "+hookHint(a.ExeDir))
	if a.CdFile != "" {
		_ = os.Truncate(a.CdFile, 0)
	}
	if err := execShell(p); err != nil {
		fmt.Fprintf(errw, "오류: 새 셸을 열지 못했습니다(%v). 직접 cd 하세요: %s\n", err, p)
	}
}
