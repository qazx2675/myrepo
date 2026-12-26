package shell

// sshwatch.go — 접속 중인 ssh 가 셸을 못 띄우고 멈췄는지 옆에서 지켜본다 (v1.18.0).
//
// ssh 줄도, 서버에서 오는 출력도 바꾸지 않는다. 보는 것은 두 가지뿐이다.
//   - 로그인이 끝났나: ssh 는 인증이 끝나야 터미널을 raw 모드로 바꾼다 (PTY 의 ICANON 이 꺼짐)
//   - 셸이 떴나: 프롬프트는 줄바꿈 없이 끝난다. "Last login …" 처럼 줄바꿈으로 끝나는 안내는 셸이 아니다
// 셸이 뜬 것을 한 번 보면 그 접속은 더 보지 않는다. 그 뒤 화면과 키는 예전과 완전히 같다.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/autostart"
	"gosh/internal/sshmin"
	"gosh/internal/width"
)

var (
	watchIdle  = 10 * time.Second // 이만큼 아무것도 안 오면 멈춘 것으로 의심
	watchProbe = 8 * time.Second  // 원인 확인 접속을 기다리는 시간
)

func init() {
	// 시험에서 짧게 줄일 때만 쓴다
	if d, err := time.ParseDuration(os.Getenv("GOSH_SSH_WATCH_IDLE")); err == nil && d > 0 {
		watchIdle = d
	}
}

type sshWatch struct {
	host, line string // line: 사용자가 친 ssh 줄 (최소 셸로 다시 들어갈 때 씀)
	min        bool   // ssh -min 접속
	termios    *unix.Termios

	raw     bool      // 로그인이 끝남
	quiet   time.Time // 마지막으로 무언가 온 시각 (raw 로 바뀐 때 포함)
	started bool      // 셸이 떴음 → 더 보지 않음
	track   lineTrack

	probing bool
	asked   bool // 물음·알림은 접속마다 단계별로 한 번
	noted   bool
	shown   int // 화면에 띄운 우리 줄 수
	askable bool
	shownAt time.Time

	killAt time.Time // 끊는 중
	killed bool      // SIGKILL 까지 보냄
}

// lineTrack 은 마지막 줄바꿈 뒤에 서버가 찍은 글자가 있는지 본다. 사용자가 친 글자의 에코는 뺀다.
type lineTrack struct {
	esc   byte // 0 | '\x1b' | '[' | ']'
	echo  []byte
	col   int  // 줄바꿈 뒤 에코된 칸 수
	real  bool // 줄바꿈 뒤 서버가 찍은 글자가 있음
	total int
	last  byte // 이 줄의 마지막 글자 (공백 제외)
	enter bool // 셸이 뜨기 전에 Enter 를 미리 쳤음
	ran   bool // 미리 친 줄이 프롬프트에 붙어 실행됐음
}

// promptEnd 는 지금 줄이 흔한 프롬프트 글자로 끝나는지 본다.
func (l *lineTrack) promptEnd() bool {
	return l.real && strings.IndexByte("#%>$", l.last) >= 0
}

func (l *lineTrack) typed(b []byte) {
	for _, c := range b {
		switch {
		case c == '\r' || c == '\n':
			l.echo = append(l.echo, '\r', '\n')
			l.enter = true
		case c == 0x7f || c == 8:
			l.echo = append(l.echo, "\b \b"...)
		case c < 0x20:
			l.echo = append(l.echo, '^', c+0x40)
		default:
			l.echo = append(l.echo, c)
		}
	}
	if len(l.echo) > 4096 {
		l.echo = nil
	}
}

func (l *lineTrack) feed(b []byte) {
	l.total += len(b)
	for _, c := range b {
		if len(l.echo) > 0 && l.esc == 0 {
			if c == l.echo[0] {
				l.echo = l.echo[1:]
				switch {
				case c == '\n':
					l.col, l.real = 0, false
				case c == '\b':
					if l.col > 0 {
						l.col--
					}
				case c >= 0x20 && (c < 0x80 || c >= 0xc0):
					l.col++
				}
				continue
			}
			l.echo = nil
		}
		switch l.esc {
		case 0x1b:
			l.esc = 0
			if c == '[' || c == ']' {
				l.esc = c
			}
			continue
		case '[':
			if c >= 0x40 && c <= 0x7e {
				l.esc = 0
			}
			continue
		case ']':
			if c == 7 {
				l.esc = 0
			} else if c == 0x1b {
				l.esc = 0x1b
			}
			continue
		}
		switch {
		case c == 0x1b:
			l.esc = 0x1b
		case c == '\n':
			l.col, l.real, l.last = 0, false, 0
		case c >= 0x20 && c != 0x7f:
			if c == ' ' && l.enter && l.promptEnd() {
				l.ran = true
			}
			l.real = true
			if c != ' ' {
				l.last = c
			}
		}
	}
}

// shellSpoke 는 시작 출력에 줄바꿈 없이 끝난 글자(프롬프트나 물음)가 있는지 본다. 초기화 명령의 에코는 뺀다.
func shellSpoke(b []byte, initCmd string) bool {
	var l lineTrack
	l.feed(bytes.TrimPrefix(b, []byte(initCmd+"\r\n")))
	return l.real
}

// watchStart 는 대화형 ssh 줄을 보낼 때 부른다.
func (s *Session) watchStart(line, host string, min bool) {
	t, _ := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS)
	s.watch = &sshWatch{host: host, line: line, min: min, termios: t, quiet: time.Now()}
}

// watchSSH 는 지금 PTY 를 잡고 있는 것이 ssh 이면 그 pid 를 돌려준다.
func (s *Session) watchSSH() int {
	pg := foreground(s.ptmFd)
	if pg <= 0 || pg == s.shellPid {
		return 0
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pg))
	if err != nil || strings.TrimSpace(string(b)) != "ssh" {
		return 0
	}
	return pg
}

// watchRaw 는 로그인이 끝났는지(ssh 가 터미널을 raw 로 바꿨는지) 다시 본다.
func (s *Session) watchRaw() bool {
	w := s.watch
	if !w.raw && s.watchSSH() != 0 {
		if t, err := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS); err == nil && t.Lflag&unix.ICANON == 0 {
			w.raw = true
			w.quiet = time.Now()
			s.watchHide()
		}
	}
	return w.raw
}

// watchOutput 은 PTY 에서 온 바이트를 화면에 내기 전에 본다. 우리 줄이 떠 있으면 먼저 거둔다.
func (s *Session) watchOutput(b []byte) {
	w := s.watch
	if w == nil || w.started {
		return
	}
	s.watchHide()
	w.quiet = time.Now()
	w.track.feed(b)
	// 안내문이 줄 중간에서 나뉘어 올 수 있으니, 프롬프트 글자로 끝나지 않으면 잠시 뒤 watchTimer 가 정한다
	if s.watchRaw() && (w.track.promptEnd() || w.track.ran || w.track.total > 32*1024) {
		w.started = true
	}
}

// watchNext 는 다음에 볼 시각이다.
func (s *Session) watchNext() (time.Time, bool) {
	w := s.watch
	if w == nil || w.started {
		return time.Time{}, false
	}
	return time.Now().Add(500 * time.Millisecond), true
}

func (s *Session) watchTimer() {
	w := s.watch
	if w == nil || w.started {
		return
	}
	if !w.killAt.IsZero() {
		if pg := s.watchSSH(); pg != 0 && !w.killed && time.Since(w.killAt) > 2*time.Second {
			w.killed = true
			syscall.Kill(-pg, syscall.SIGKILL)
			if w.termios != nil {
				unix.IoctlSetTermios(s.ptmFd, unix.TCSETS, w.termios)
			}
		}
		return
	}
	pid := s.watchSSH()
	if pid == 0 {
		return
	}
	raw := s.watchRaw()
	if raw && (w.track.real || s.alt) {
		w.started = time.Since(w.quiet) > 300*time.Millisecond
		return
	}
	if s.watchOff || s.alt || s.mode != mRunning || !s.vt.inGround() || w.shown > 0 || time.Since(w.quiet) < watchIdle {
		return
	}
	sec := int(watchIdle / time.Second)
	switch {
	case !raw:
		if w.noted || w.track.real || s.waitingSecret() {
			return // 비밀번호·지문 확인 같은 물음이 떠 있음
		}
		w.noted = true
		s.watchShow(false,
			fmt.Sprintf("[gosh] %s: %d초 넘게 응답이 없습니다 (%s)", w.host, sec, tcpState(pid)),
			"       Ctrl+C 접속 취소 · 그대로 두면 계속 기다립니다")
	case w.min:
		if w.asked {
			return
		}
		w.asked = true
		s.watchShow(false,
			fmt.Sprintf("[gosh] %s: 최소 셸도 %d초 넘게 열리지 않습니다", w.host, sec),
			"       그 서버의 ~/.cshrc·/etc/csh.cshrc 가 멈춘 폴더를 읽는 것 같습니다",
			"       Ctrl+C 접속 취소 · 그대로 두면 계속 기다립니다")
	case !w.asked && !w.probing:
		w.probing = true
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		args := strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
		if err != nil || len(args) < 2 {
			s.watchAsk(sshmin.Unknown)
			return
		}
		ch := s.probeCh
		s.probes++
		go func() { ch <- probeResult{w, sshmin.Probe(args[1:], watchProbe)} }()
	}
}

type probeResult struct {
	w *sshWatch
	c sshmin.Cause
}

// watchProbed 는 원인 확인이 끝나면 불린다. 그 사이 셸이 떴거나 접속이 끝났으면 아무것도 안 한다.
func (s *Session) watchProbed(r probeResult) {
	w := r.w
	if s.watch != w || w.started || w.asked || !w.killAt.IsZero() || s.watchOff || s.alt || s.mode != mRunning ||
		!s.vt.inGround() || s.watchSSH() == 0 {
		return
	}
	if time.Since(w.quiet) < watchIdle {
		w.probing = false // 그 사이 무언가 왔음: 다시 조용해지면 새로 본다
		return
	}
	s.watchAsk(r.c)
}

func (s *Session) watchAsk(c sshmin.Cause) {
	w := s.watch
	w.asked = true
	why := ""
	switch c {
	case sshmin.Autofs:
		why = "원인: 그 서버의 로그인이 autofs 응답을 기다리며 멈춰 있음"
	case sshmin.NFS:
		why = "원인: 그 서버의 로그인이 NFS 응답을 기다리며 멈춰 있음"
	case sshmin.Reached:
		why = "원인은 모름 (autofs·NFS 를 기다리는 로그인은 안 보임). 최소 셸은 열립니다"
	case sshmin.Stuck:
		why = "확인용 접속도 멈춤: ~/.cshrc 쪽에서 멈춘 것이면 최소 셸도 안 열립니다"
	default:
		why = "원인은 확인하지 못함"
	}
	s.watchShow(true,
		fmt.Sprintf("[gosh] %s: 로그인은 됐는데 셸이 %d초 넘게 뜨지 않습니다", w.host, int(watchIdle/time.Second)),
		"       "+why,
		"       최소 셸(/bin/sh)로 들어갈까요? y 예 · n 계속 기다리기 · Ctrl+C 취소")
}

// watchShow 는 커서 아래에 우리 줄을 띄운다. 폭을 넘지 않게 잘라 줄 수가 어긋나지 않게 한다.
func (s *Session) watchShow(ask bool, lines ...string) {
	w := s.watch
	for _, l := range lines {
		s.out.WriteString("\r\n\x1b[0;33m" + width.Truncate(l, s.cols-1) + "\x1b[0m")
	}
	w.shown, w.askable, w.shownAt = len(lines), ask, time.Now()
}

// watchHide 는 우리 줄을 지우고 커서를 원래 자리로 돌린다.
func (s *Session) watchHide() {
	w := s.watch
	if w == nil || w.shown == 0 {
		return
	}
	if w.shown > 1 {
		fmt.Fprintf(&s.out, "\x1b[%dA", w.shown-1)
	}
	s.out.WriteString("\r\x1b[J\x1b[A")
	if w.track.col > 0 {
		fmt.Fprintf(&s.out, "\x1b[%dC", w.track.col)
	}
	w.shown, w.askable = 0, false
}

// watchKey 는 셸이 뜨기 전에 친 키를 본다. true 면 이 키는 서버로 보내지 않는다.
func (s *Session) watchKey(k key) bool {
	w := s.watch
	if w == nil || w.started {
		return false
	}
	if !w.killAt.IsZero() {
		return true // 끊는 중
	}
	if k.kind == kCtrl && k.r == 'c' {
		if !s.watchRaw() || s.watchSSH() == 0 || w.track.real || s.alt {
			return false // 로그인 전에는 예전부터 ssh 가 Ctrl+C 로 끝난다
		}
		s.watchHide()
		s.out.WriteString("\r\n\x1b[2;36m[gosh] " + w.host + " 접속을 취소했습니다\x1b[0m\r\n")
		s.queue = nil // 이어서 붙여넣은 줄이 이 서버에서 실행되지 않게
		if s.pastedTail {
			s.pending, s.pastedTail = "", false
		}
		s.watchKill()
		return true
	}
	if w.askable && k.kind == kRune {
		switch k.r {
		case 'y', 'Y', 'ㅛ':
			if time.Since(w.shownAt) < 700*time.Millisecond {
				return true // 물음이 뜨는 순간에 치던 글자
			}
			s.watchHide()
			s.out.WriteString("\r\n")
			s.minNext = w.line
			s.watchKill()
			return true
		case 'n', 'N', 'ㅜ':
			s.watchHide()
			return true
		}
	}
	raw := k.raw
	if k.kind == kPaste {
		raw = k.text
	}
	w.track.typed([]byte(raw))
	return false
}

// watchKill 은 로컬 ssh 만 끝낸다. ssh 는 SIGTERM 을 받으면 터미널을 되돌리고 끝난다.
func (s *Session) watchKill() {
	s.watch.killAt = time.Now()
	if pg := s.watchSSH(); pg != 0 {
		syscall.Kill(-pg, syscall.SIGTERM)
	}
}

// waitingSecret 은 에코가 꺼졌는지(비밀번호 입력 중) 본다.
func (s *Session) waitingSecret() bool {
	t, err := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS)
	return err == nil && t.Lflag&unix.ECHO == 0
}

// tcpState 는 ssh 의 연결이 맺어졌는지 /proc 에서 읽어 말로 돌려준다.
func tcpState(pid int) string {
	ents, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	ino := map[string]bool{}
	for _, e := range ents {
		l, _ := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, e.Name()))
		if strings.HasPrefix(l, "socket:[") {
			ino[strings.TrimSuffix(l[8:], "]")] = true
		}
	}
	for _, f := range []string{"tcp", "tcp6"} {
		b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/net/%s", pid, f))
		for _, l := range bytes.Split(b, []byte("\n")) {
			c := strings.Fields(string(l))
			if len(c) < 10 || !ino[c[9]] {
				continue
			}
			if st, _ := strconv.ParseInt(c[3], 16, 32); st == 1 {
				return "연결은 됐지만 로그인이 끝나지 않음"
			}
			return "아직 연결되지 않음"
		}
	}
	return "로그인이 끝나지 않음"
}

// ---------------- ssh -min ----------------

// minLine 은 "ssh -min [옵션] 서버" 를 gosh 가 실행할 줄로 바꾼다. 못 바꾸면 까닭을 돌려준다.
func (s *Session) minLine(line string) (cmd, host, why string) {
	args, ok := sshmin.FromLine(line)
	if !ok {
		return "", "", ""
	}
	plain := "ssh " + strings.Join(args, " ")
	host, ok = autostart.SSHTarget(plain)
	if !ok {
		return "", "", "사용법: ssh -min [ssh 옵션] 서버   (명령·파이프·따옴표는 같이 쓸 수 없습니다)"
	}
	return s.minCommand(plain, host)
}

func (s *Session) minCommand(plain, host string) (string, string, string) {
	bin := filepath.Join(s.cfg.Home, "bin", "gosh")
	if s.cfg.Home == "" || strings.ContainsAny(bin, " '\"$`\\!*?[]{}()<>|&;") {
		return "", "", "gosh 설치 경로를 알 수 없어 ssh -min 을 쓸 수 없습니다"
	}
	opt := " "
	if s.jumpOff {
		opt = " -nojump "
	}
	return bin + " -sshmin" + opt + strings.Join(strings.Fields(plain)[1:], " "), host, ""
}

// runMin 은 최소 셸 접속 줄을 하위 셸로 보낸다.
func (s *Session) runMin(cmd, host string) {
	s.echo = []byte(cmd + "\r\n")
	s.handOff()
	s.hlBeforeRun(cmd)
	s.watchStart("", host, true)
	s.writePTY([]byte(cmd + "\n"))
}

// toggleWatch 는 프롬프트의 F4: 이 창에서 멈춘 ssh 를 알아채고 묻는 기능을 끄고 켠다.
func (s *Session) toggleWatch() {
	s.watchOff = !s.watchOff
	if s.watchOff {
		s.promptNote("[gosh] ssh 멈춤 감지 끔 (이 창). 멈춰도 묻지 않습니다. ssh -min 서버 와 Ctrl+C 취소는 그대로 됩니다. 켜기: F4")
	} else {
		s.promptNote(fmt.Sprintf("[gosh] ssh 멈춤 감지 켬 (이 창). 로그인 뒤 %d초 넘게 셸이 안 뜨면 최소 셸로 들어갈지 묻습니다. 끄기: F4", int(watchIdle/time.Second)))
	}
}

func (s *Session) watchHint() string {
	if s.watchOff {
		return " · F4 멈춤 감지 켜기"
	}
	return " · F4 멈춤 감지 끄기"
}
