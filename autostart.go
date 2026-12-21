package main

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// 자동 실행: 지정한 호스트 이름(예: svr*)의 서버에 대화형으로 로그인하면 NFS 의 gosh 를 바로 띄운다.
// <GOSH_HOME>/autostart.csh 가 로그인 셸(~/.login 또는 /etc/csh.login 끝의 한 줄)에서 불려
//   gosh -autostart-check 로 조건을 보고, 맞으면 exec gosh -auto 로 로그인 셸을 gosh 로 바꾼다.
// 그래서 ssh 로 svr1↔svr2 를 오가도 접속 하나에 gosh 하나뿐이고, 접속을 끊으면 함께 끝난다.

// autostartPatterns 는 <home>/etc/autostart.conf 의 호스트 이름 패턴(한 줄에 하나, # 주석)을 읽는다.
func autostartPatterns(h string) ([]string, error) {
	f, err := os.Open(filepath.Join(h, "etc", "autostart.conf"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var pats []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimRight(sc.Text(), "\r"))
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		for _, w := range strings.Fields(l) {
			pats = append(pats, w)
		}
	}
	return pats, nil
}

// hostMatches 는 호스트 이름(전체·점 앞 짧은 이름)이 패턴 중 하나와 맞는지 본다 (대소문자 무시, * ? [] 사용).
func hostMatches(host string, pats []string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	short := host
	if i := strings.IndexByte(host, '.'); i > 0 {
		short = host[:i]
	}
	for _, p := range pats {
		lp := strings.ToLower(p)
		for _, h := range []string{short, host} {
			if ok, err := path.Match(lp, h); err == nil && ok {
				return p, true
			}
		}
	}
	return "", false
}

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
func autostartCheck(h string, verbose bool) int {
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
	pats, err := autostartPatterns(h)
	if err != nil {
		return no(filepath.Join(h, "etc", "autostart.conf") + " 이 없습니다")
	}
	host, _ := os.Hostname()
	p, ok := hostMatches(host, pats)
	if !ok {
		return no("호스트 이름 " + host + " 이 autostart.conf 패턴과 맞지 않습니다")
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
