package shell

import (
	"fmt"
	"gosh/internal/sshjump"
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

// sshHandoff 는 이 줄이 다른 서버로 들어가는 대화형 ssh 인지 본다.
// autostart.conf 패턴 서버에선 원격 gosh 가 자기 상태창을 그리고, 그 밖의 서버에선 원격 셸이 화면 전체를 쓰므로,
// 접속한 동안 우리 상태창을 내리고 돌아오면 다시 띄운다 (v1.8.1부터 패턴과 상관없이).
// 원격 명령이 붙은 ssh(ssh 호스트 uptime), -T·-N 등은 그대로 둔다.
func (s *Session) sshHandoff(line string) bool {
	if !s.statusOn {
		return false
	}
	_, ok := autostart.SSHTarget(line)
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
func (s *Session) takeBack() bool {
	if !s.handedOff {
		return false
	}
	s.handedOff = false
	s.statusOn = !s.cfg.NoStatus && s.rows >= 4
	if !s.statusOn {
		return true
	}
	s.lkLines = s.lkRows()
	s.lkN = len(s.lkLines)
	n := s.bar()
	// 커서 줄 아래로 n 줄을 비워(화면 끝이면 위로 밀림) 상태창 자리를 만든다.
	// 원격 프로그램이 스크롤 영역을 남기고 끊겼어도 밀리도록 먼저 화면 전체로 푼다
	s.out.WriteString("\x1b[0m\x1b7\x1b[r\x1b8" + strings.Repeat("\n", n) + fmt.Sprintf("\x1b[%dA", n))
	s.applyRegion()
	setWinsize(s.ptmFd, s.childRows(), s.cols)
	s.needStatus = true
	return true
}

// keepAboveBar 는 프롬프트 줄이 아래 상태줄·lk 줄 자리에 있으면 그 줄을 셸 영역 마지막 줄로 끌어올린다.
// less·top·vim 이 떠 있는 동안 창 크기가 바뀌면, 끝날 때 터미널이 되돌린 커서가 상태줄 자리에 놓여
// 프롬프트와 출력이 상태창에 가려진 채 계속된다 (스크롤 영역 밖이라 줄바꿈해도 안 밀림).
// 화면 전체를 스크롤 영역으로 잠깐 풀고 상태창 줄 수만큼 줄바꿈한 뒤 그만큼 올라가면,
// 커서가 이미 셸 영역 안이면 제자리로 돌아오고(화면 변화 없음), 상태창 자리였으면 내용이 그만큼 위로 밀린다.
func (s *Session) keepAboveBar() {
	if !s.statusOn || s.alt {
		return
	}
	n := s.bar()
	s.out.WriteString("\x1b7\x1b[r\x1b8" + strings.Repeat("\n", n) + fmt.Sprintf("\x1b[%dA", n))
	s.applyRegion()
	s.needStatus = true
}

// jumpWrap 은 GOSH_SSH_JUMP(경유 서버)가 있을 때 친 줄이 ssh·scp 로 시작하면 앞에
// "<GOSH_HOME>/bin/gosh -sshjump" 를 붙인다. 그 gosh 가 하위 셸의 실제 환경변수를 다시 보고
// ping 한 번으로 직접 닿는지 확인한 뒤 ssh·scp 를 그대로 또는 -J 를 붙여 실행한다.
// 변수가 없거나, ssh·scp 가 alias 이거나, 경로를 안전하게 넘길 수 없으면 줄은 그대로다.
// gossh·goscp 는 이름이 달라 건드리지 않는다.
func (s *Session) jumpWrap(line string) string {
	if sshjump.Value(s.jumpVal) == "" || s.cfg.Home == "" || strings.ContainsAny(line, "\n\r") {
		return line
	}
	t := strings.TrimLeft(line, " \t")
	f := strings.Fields(t)
	if len(f) < 2 || (f[0] != "ssh" && f[0] != "scp") || s.aliases[f[0]] {
		return line
	}
	bin := filepath.Join(s.cfg.Home, "bin", "gosh")
	if strings.ContainsAny(bin, " '\"$`\\!*?[]{}()<>|&;") {
		return line
	}
	return bin + " -sshjump " + t
}
