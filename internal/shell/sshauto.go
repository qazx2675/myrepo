package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gosh/internal/autostart"
)

// sshRewrite 는 gosh 안에서 친 "ssh 호스트" 가 etc/autostart.conf 패턴과 맞으면,
// 접속한 서버에서도 같은 NFS 경로의 gosh 를 이어서 띄우도록 원격 명령을 붙인다.
// 원격 서버에는 아무 설정도 필요 없다. 원격에서 gosh 에 닿지 못하면(NFS 미마운트·5초 무응답) 평소 로그인 셸이 뜬다.
// 원격 명령이 있는 ssh, scp, -T·-N 등은 그대로 둔다. 끄기: setenv GOSH_SSH_AUTO off
func (s *Session) sshRewrite(line string) (string, string) {
	if strings.EqualFold(os.Getenv("GOSH_SSH_AUTO"), "off") || s.cfg.Home == "" {
		return line, ""
	}
	host, ok := autostart.SSHTarget(line)
	if !ok {
		return line, ""
	}
	pats, err := autostart.Patterns(s.cfg.Home)
	if err != nil {
		return line, ""
	}
	if _, ok := autostart.Match(host, pats); !ok {
		return line, ""
	}
	bin := filepath.Join(s.cfg.Home, "bin", "gosh")
	if strings.ContainsAny(bin, " '\"$`\\!") {
		return line, "" // 따옴표로 안전하게 넘길 수 없는 경로
	}
	// 원격 로그인 셸(csh·bash 모두)에서 해석된다: gosh 에 5초 안에 닿으면 gosh, 아니면 평소 로그인 셸
	remote := "/usr/bin/timeout 5 /usr/bin/test -x " + bin + " && exec " + bin + " -remote || exec $SHELL -l"
	f := strings.Fields(strings.TrimSpace(line))
	out := "ssh -t " + strings.Join(f[1:], " ") + " '" + remote + "'"
	return out, host
}

// sshHandoff 는 이 줄이 autostart.conf 패턴 서버로 들어가는 대화형 ssh 인지 본다.
// 그런 서버에선 원격 gosh 가 자기 상태창을 그리므로, 접속한 동안 우리 상태창을 내려 겹치지 않게 한다.
func (s *Session) sshHandoff(line string) bool {
	if !s.statusOn || s.cfg.Home == "" {
		return false
	}
	host, ok := autostart.SSHTarget(line)
	if !ok {
		return false
	}
	pats, err := autostart.Patterns(s.cfg.Home)
	if err != nil {
		return false
	}
	_, ok = autostart.Match(host, pats)
	return ok
}

// handOff 는 화면 아래 상태줄·lk 줄을 지우고 스크롤 영역을 풀어, 하위 셸(ssh)에 화면 전체를 준다.
func (s *Session) handOff() {
	if !s.statusOn || s.handedOff {
		return
	}
	for r := s.rows - s.bar() + 1; r <= s.rows; r++ {
		s.out.WriteString(fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[0m\x1b[2K\x1b8", r))
	}
	s.out.WriteString("\x1b7\x1b[r\x1b8")
	s.statusOn = false
	s.handedOff = true
	s.lkN = 0
	setWinsize(s.ptmFd, s.rows, s.cols)
}

// takeBack 은 ssh 가 끝나 프롬프트로 돌아오면 상태줄·lk 줄을 다시 연다.
func (s *Session) takeBack() {
	if !s.handedOff {
		return
	}
	s.handedOff = false
	s.statusOn = !s.cfg.NoStatus && s.rows >= 4
	if !s.statusOn {
		return
	}
	s.lkLines = s.lkRows()
	s.lkN = len(s.lkLines)
	n := s.bar()
	// 커서 줄 아래로 n 줄을 비워(화면 끝이면 위로 밀림) 상태창 자리를 만든다
	s.out.WriteString("\x1b[0m" + strings.Repeat("\n", n) + fmt.Sprintf("\x1b[%dA", n))
	s.applyRegion()
	setWinsize(s.ptmFd, s.childRows(), s.cols)
	s.needStatus = true
}
