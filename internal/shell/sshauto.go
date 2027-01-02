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
	outer := ""
	if s.sv.rec != nil || s.sv.outer {
		outer = outerEnv + "=" + outerSave + " " // 원격에서 친 save 를 이 창이 받을 수 있음
	}
	if s.sp.on {
		outer += SplitVia + "=1 " // 원격 gosh 도 나눈 화면에 상태를 알린다
	}
	if outer != "" {
		outer = "/usr/bin/env " + outer
	}
	// 원격 로그인 셸(csh·bash 모두)에서 해석된다: gosh 에 5초 안에 닿으면 gosh, 아니면 평소 로그인 셸
	remote := "/usr/bin/timeout 5 /usr/bin/test -x " + bin + " && exec " + outer + bin + " -remote || exec $SHELL -l"
	f := strings.Fields(strings.TrimSpace(line))
	out := "ssh -t " + strings.Join(f[1:], " ") + " '" + remote + "'"
	return out, host
}

// sshHandoff 는 이 줄이 다른 서버로 들어가는 대화형 ssh 인지 본다.
// autostart.conf 패턴 서버에선 원격 gosh 가 자기 상태창을 그리고, 그 밖의 서버에선 원격 셸이 화면 전체를 쓰므로,
// 접속한 동안 우리 상태창을 내리고 돌아오면 다시 띄운다 (v1.8.1부터 패턴과 상관없이).
// 원격 명령이 붙은 ssh(ssh 호스트 uptime), -T·-N 등은 그대로 둔다.
func (s *Session) sshHandoff(line string) bool {
	if !s.statusOn && !s.sp.on {
		return false
	}
	if splitLine(line) {
		return true // gosh -split 에도 창 전체를 내준다
	}
	_, ok := autostart.SSHTarget(line)
	return ok
}

// handOff 는 화면 아래 상태줄·lk 줄을 지우고 스크롤 영역을 풀어, 하위 셸(ssh)에 화면 전체를 준다.
func (s *Session) handOff() {
	if !s.statusOn || s.handedOff {
		s.handedOff = s.handedOff || s.sp.on // 나눈 칸에는 지울 상태줄이 없다
		return
	}
	s.out.WriteString(s.barsErase())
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
	s.out.WriteString(s.barsRoom())
	s.needStatus = true
}

// jumpWrap 은 GOSH_SSH_JUMP(경유 서버)가 있을 때 친 줄이 ssh·scp 로 시작하면 앞에
// "<GOSH_HOME>/bin/gosh -sshjump" 를 붙인다. 그 gosh 가 하위 셸의 실제 환경변수를 다시 보고
// ping 한 번으로 직접 닿는지 확인한 뒤 ssh·scp 를 그대로 또는 -J 를 붙여 실행한다.
// 변수가 없거나, ssh·scp 가 alias 이거나, 경로를 안전하게 넘길 수 없으면 줄은 그대로다.
// gossh·goscp 는 이름이 달라 건드리지 않는다.
func (s *Session) jumpWrap(line string) string {
	if sshjump.Value(s.jumpVal) == "" || s.jumpOff || s.cfg.Home == "" || strings.ContainsAny(line, "\n\r") {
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

// toggleJump 는 프롬프트의 F3: 이 창의 ssh·scp 경유를 켜고 끈다. 하위 셸에는 아무것도 보내지
// 않으므로 csh 변수·기록에 흔적이 없고, 치던 줄과 커서는 메시지 아래에 그대로 다시 그린다.
func (s *Session) toggleJump() {
	j := sshjump.Value(s.jumpVal)
	var msg string
	if j == "" {
		msg = "[gosh] 경유 서버가 없습니다. ~/.cshrc 에 setenv " + sshjump.EnvName + " jumphost 처럼 넣으면 F3 으로 켜고 끌 수 있습니다."
	} else {
		s.jumpOff = !s.jumpOff
		name := sshjump.JumpName(j)
		if s.jumpOff {
			msg = "[gosh] ssh·scp 경유 끔 (이 창). 직접 닿지 않는 서버는 예전처럼 " + name + " 에 먼저 접속해야 합니다. 켜기: F3"
		} else {
			msg = "[gosh] ssh·scp 경유 켬 (이 창). 직접 닿지 않는 서버는 " + name + " 경유로 접속합니다. 끄기: F3"
		}
	}
	s.promptNote(msg)
}

// promptNote 는 프롬프트에서 치던 줄과 커서를 그대로 둔 채 안내 한 줄을 끼워 넣는다.
func (s *Session) promptNote(msg string) {
	saved := append([]rune(nil), s.buf.r...)
	cur := s.buf.cur
	s.finishLine()
	s.out.WriteString("\x1b[2;36m" + msg + "\x1b[0m\r\n")
	s.redrawPrompt()
	s.buf.r = saved
	s.buf.cur = cur
	s.render()
}

// jumpHint 는 상태바 프롬프트 안내에 붙일 F3 설명 (경유 서버가 없으면 빈 문자열).
func (s *Session) jumpHint() string {
	if sshjump.Value(s.jumpVal) == "" {
		return ""
	}
	if s.jumpOff {
		return " · F3 경유 켜기"
	}
	return " · F3 경유 끄기"
}
