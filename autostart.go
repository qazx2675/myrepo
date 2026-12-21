package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"gosh/internal/autostart"
)

// 자동 실행: 지정한 호스트 이름(예: svr*)의 서버에 대화형으로 로그인하면 NFS 의 gosh 를 바로 띄운다.
// <GOSH_HOME>/autostart.csh 가 로그인 셸(~/.login 또는 /etc/csh.login 끝의 한 줄)에서 불려
//   gosh -autostart-check 로 조건을 보고, 맞으면 exec gosh -auto 로 로그인 셸을 gosh 로 바꾼다.
// 그래서 ssh 로 svr1↔svr2 를 오가도 접속 하나에 gosh 하나뿐이고, 접속을 끊으면 함께 끝난다.

// goshAncestor 는 이 프로세스의 조상 가운데 gosh 가 있는지 본다 (같은 서버에서 su - 등으로 겹치는 것 막기).
// ssh 로 다른 서버에 들어간 경우 조상은 sshd 라서 걸리지 않는다.
func goshAncestor() (int, bool) {
	pid := os.Getppid()
	for i := 0; i < 64 && pid > 1; i++ {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return 0, false
		}
		s := string(b)
		l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if l < 0 || r < l {
			return 0, false
		}
		if s[l+1:r] == "gosh" {
			return pid, true
		}
		f := strings.Fields(s[r+1:])
		if len(f) < 2 {
			return 0, false
		}
		pid, _ = strconv.Atoi(f[1])
	}
	return 0, false
}

// autostartCheck 는 자동 실행해도 되는지 본다. 0 이면 실행, 1 이면 평소 셸 그대로.
// remote 면(다른 서버의 gosh 가 ssh 로 띄움) 호스트 이름 패턴은 접속한 쪽이 이미 봤으므로 다시 보지 않는다.
func autostartCheck(h string, verbose bool) int { return autoCheck(h, verbose, false) }

func autoCheck(h string, verbose, remote bool) int {
	no := func(why string) int {
		if verbose {
			fmt.Fprintln(os.Stderr, "자동 실행 안 함: "+why)
		}
		return 1
	}
	if os.Getenv("GOSH_ACTIVE") == "1" {
		return no("이미 gosh 안입니다")
	}
	if os.Getenv("GOSH_NO_AUTO") != "" {
		return no("GOSH_NO_AUTO 가 설정되어 있습니다")
	}
	if !isTTY(os.Stdin) || !isTTY(os.Stdout) {
		return no("터미널 접속이 아닙니다 (scp·ssh 명령 실행 등)")
	}
	if t := os.Getenv("TERM"); t == "" || t == "dumb" {
		return no("TERM 이 비었거나 dumb 입니다")
	}
	if hd, err := os.UserHomeDir(); err == nil {
		if _, err := os.Stat(filepath.Join(hd, ".gosh", "noauto")); err == nil {
			return no("~/.gosh/noauto 파일이 있습니다")
		}
	}
	host, _ := os.Hostname()
	p := "(ssh 로 이어 감)"
	if !remote {
		pats, err := autostart.Patterns(h)
		if err != nil {
			return no(autostart.ConfPath(h) + " 이 없습니다")
		}
		var ok bool
		p, ok = autostart.Match(host, pats)
		if !ok {
			return no("호스트 이름 " + host + " 이 autostart.conf 패턴과 맞지 않습니다")
		}
	}
	if pid, ok := goshAncestor(); ok {
		return no(fmt.Sprintf("이 서버에서 이미 gosh(pid %d) 안입니다", pid))
	}
	if verbose {
		fmt.Fprintf(os.Stderr, "자동 실행: 호스트 %s 이 패턴 %s 과 맞습니다\n", host, p)
	}
	return 0
}

// autoFallback 은 -auto 로 시작한 gosh 가 뜨지 못했을 때 로그인 셸을 평소대로 이어 준다
// (GOSH_NO_AUTO 를 넣어 다시 자동 실행하지 않음). 이렇게 해서 gosh 문제로 로그인이 막히지 않는다.
func autoFallback(sh string) {
	if sh == "" {
		for _, c := range []string{"/bin/tcsh", "/bin/csh"} {
			if _, err := os.Stat(c); err == nil {
				sh = c
				break
			}
		}
	}
	if sh == "" {
		return
	}
	os.Setenv("GOSH_NO_AUTO", "1")
	fmt.Fprintln(os.Stderr, "gosh: 자동 실행에 실패해 평소 셸로 계속합니다.")
	syscall.Exec(sh, []string{"-" + filepath.Base(sh)}, os.Environ())
}

// autoPlain 은 자동 실행 조건이 안 맞을 때 조용히 평소 로그인 셸로 바꾼다 (다시 자동 실행하지 않음).
func autoPlain(sh string) {
	if sh == "" {
		return
	}
	os.Setenv("GOSH_NO_AUTO", "1")
	syscall.Exec(sh, []string{"-" + filepath.Base(sh)}, os.Environ())
}
