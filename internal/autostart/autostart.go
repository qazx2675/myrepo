// Package autostart 는 gosh 를 이어서 띄울 호스트 이름 패턴(etc/autostart.conf)을 다룬다.
package autostart

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ConfPath 는 패턴 파일 위치이다.
func ConfPath(home string) string { return filepath.Join(home, "etc", "autostart.conf") }

// Patterns 는 패턴 파일을 읽는다 (한 줄에 여러 개, # 주석).
func Patterns(home string) ([]string, error) {
	f, err := os.Open(ConfPath(home))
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
		pats = append(pats, strings.Fields(l)...)
	}
	return pats, nil
}

// Match 는 호스트 이름(전체·점 앞 짧은 이름)이 패턴 중 하나와 맞는지 본다 (대소문자 무시, * ? [] 사용).
func Match(host string, pats []string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", false
	}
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

// ssh 옵션 중 값을 하나 더 받는 것
const sshArgOpts = "BbcDEeFIiJLlmOoPpQRSWw"

// SSHArgOpts 는 값을 받는 ssh 옵션 글자다.
const SSHArgOpts = sshArgOpts

// SSHTarget 은 "ssh [옵션] 대상" 처럼 원격 명령 없이 대화형으로 들어가는 ssh 줄이면 대상 호스트 이름을 돌려준다.
// 원격 명령·-T·-N·-f·-W 등 터미널을 쓰지 않는 형태, 따옴표·리다이렉션·파이프가 든 줄이면 ok=false.
func SSHTarget(line string) (host string, ok bool) {
	t := strings.TrimSpace(line)
	if t == "" || strings.ContainsAny(t, "'\"`$|&;<>(){}\\*?[]!~") {
		return "", false
	}
	f := strings.Fields(t)
	if len(f) < 2 || f[0] != "ssh" {
		return "", false
	}
	dest := ""
	for i := 1; i < len(f); i++ {
		a := f[i]
		if dest != "" {
			return "", false // 대상 뒤에 무엇이 더 있으면 원격 명령
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if a == "--" {
				continue
			}
			for j := 1; j < len(a); j++ {
				c := a[j]
				switch c {
				case 'T', 'N', 'f', 'W', 'O', 'G', 'V', 's', 'Q':
					return "", false
				}
				if strings.IndexByte(sshArgOpts, c) >= 0 {
					if j == len(a)-1 {
						i++ // 값은 다음 칸
					}
					break
				}
			}
			continue
		}
		dest = a
	}
	if dest == "" {
		return "", false
	}
	h := strings.TrimPrefix(dest, "ssh://")
	if i := strings.LastIndexByte(h, '@'); i >= 0 {
		h = h[i+1:]
	}
	if strings.HasPrefix(dest, "ssh://") {
		if i := strings.IndexByte(h, ':'); i >= 0 {
			h = h[:i]
		}
	}
	return h, h != ""
}
