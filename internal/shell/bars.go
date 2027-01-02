package shell

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"gosh/internal/width"
)

// 화면 아래 상태줄·lk 줄(이하 상태창)을 터미널 크기가 바뀌어도 늘 맨 아래 한 벌만 있게 지키는 곳 (v1.17.0).
//
// 터미널은 크기가 바뀌면 화면 내용을 제 나름대로 옮긴다: 늘리면 상태창이 예전 자리에 그대로 남거나 스크롤백과 함께
// 내려오고, 줄이면 커서 줄이 상태창 자리로 밀리고, 폭이 바뀌면 긴 줄을 다시 접는다(VTE 등). 그래서 예전 상태창이
// 어느 줄에 있는지는 줄 번호로 알 수 없다. 대신 늘 지켜지는 사실 두 가지만 쓴다.
//   1. 상태창은 언제나 커서보다 아래에 있다 → 커서(프롬프트 첫 줄) 아래를 지우면 예전 상태창이 모두 사라진다.
//   2. 화면 끝은 터미널이 안다 → 줄 번호 대신 "맨 아래로 보낸 뒤 n 줄 위" 로 그리면, 끌기처럼 크기가 연달아 바뀌어
//      우리가 아는 크기가 한 발 늦어도 맨 아래에 그려진다.

// resizeSettle 은 크기 변경이 멎은 뒤 마지막으로 한 번 더 맞추기까지 기다리는 시간.
const resizeSettle = 60 * time.Millisecond

// longSettle 은 입력이 여러 줄로 접혀 있거나 명령이 도는 중일 때의 같은 시간. 접힌 줄은 첫 줄로 올라갈 줄 수가 폭에
// 달려 있어 끌기 도중에 그리다가 폭이 또 바뀌면 앞의 출력을 건드릴 수 있고, 도는 중에는 출력이 상태창을 밀어 올릴 수
// 있으므로 확실히 멎은 뒤에 그린다.
const longSettle = 150 * time.Millisecond

func (s *Session) settleLong() time.Time {
	d := longSettle
	if os.Getenv("TMUX") != "" {
		d = 400 * time.Millisecond // tmux 는 크기 변경을 0.25초씩 묶어 늦게 알린다
	}
	return time.Now().Add(d)
}

// toBar 는 상태창 첫 줄 첫 칸으로 가는 제어열이다 (화면 맨 아래 기준).
func toBar(n int) string {
	if n <= 1 {
		return "\x1b[9999;1H"
	}
	return fmt.Sprintf("\x1b[9999;1H\x1b[%dA", n-1)
}

// barsErase 는 화면에 있는 상태창 줄을 지우는 제어열이다. 커서·글자색은 그대로 둔다.
func (s *Session) barsErase() string {
	if !s.statusOn || !s.barsShown {
		return ""
	}
	s.barsShown = false
	return "\x1b7\x1b[0m" + toBar(s.bar()) + "\x1b[J\x1b8"
}

// barsRoom 은 커서 줄 아래에 상태창 줄 수만큼 자리를 내고 스크롤 영역을 다시 잡는 제어열이다.
// 화면 전체를 스크롤 영역으로 잠깐 풀고 줄바꿈한 뒤 그만큼 올라가므로, 커서가 이미 셸 영역 안이면 화면은 그대로다.
func (s *Session) barsRoom() string {
	n := s.bar()
	return "\x1b7\x1b[r\x1b8" + strings.Repeat("\n", n) + fmt.Sprintf("\x1b[%dA", n) + s.regionSeq()
}

func (s *Session) regionSeq() string {
	return fmt.Sprintf("\x1b7\x1b[1;%dr\x1b8", s.rows-s.bar())
}

// eraseBelow 는 커서부터 화면 끝까지 지우는 제어열이다 (글자색은 그대로 둔다).
// 맨 위 첫 칸에서 \e[J 를 받으면 화면을 스크롤백으로 넘기는 터미널(tmux)이 있어, 그 줄은 \e[K 로 지우고 한 칸 옆에서 지운다.
const eraseBelow = "\x1b7\x1b[0m\x1b[K\x1b[C\x1b[J\x1b8"

// 나눈 화면은 전체 화면 프로그램이 켜지는 바로 그때 칸을 키운다. 켜지는 중인 vim 9 는 그 SIGWINCH 를 가끔 놓쳐
// 왼쪽 위에 작게 그려진 채 남는다. 그래서 켠 지 얼마 안 된 프로그램에는 잠시 뒤 한 번 더 알린다.
const (
	nudgeFor  = 2 * time.Second
	nudgeWait = 300 * time.Millisecond
)

func (s *Session) nudge(now time.Time) {
	if s.nudgeAt.IsZero() || now.Before(s.nudgeAt) {
		return
	}
	s.nudgeAt = time.Time{}
	if pg := foreground(s.ptmFd); s.alt && pg > 1 && pg != s.shellPid {
		syscall.Kill(-pg, syscall.SIGWINCH)
	}
}

// resize 는 SIGWINCH 를 받으면 새 크기에 맞춰 상태창과 프롬프트를 다시 놓는다.
func (s *Session) resize() {
	rows, cols, err := getWinsize(s.ttyFd)
	if err != nil || rows == 0 {
		return
	}
	if s.alt && s.vt.need > 0 && time.Since(s.lastOut) < midWait {
		s.sizeHeld, s.settleAt = true, s.lastOut.Add(midWait)
		return
	}
	s.sizeHeld = false
	oldRows, oldBar, wasOn := s.rows, s.bar(), s.statusOn
	s.rows, s.cols = rows, cols
	s.recordSize()
	s.statusOn = !s.cfg.NoStatus && rows >= 4 && !s.handedOff
	s.lkLines = s.lkRows()
	s.lkN = 0
	if s.statusOn {
		s.lkN = len(s.lkLines)
	}
	setWinsize(s.ptmFd, s.childRows(), cols) // 하위 셸의 SIGWINCH 는 커널이 보낸다
	if s.sp.on && s.alt && time.Since(s.altAt) < nudgeFor {
		s.nudgeAt = time.Now().Add(nudgeWait)
	}
	s.settleAt = time.Now().Add(resizeSettle)
	switch {
	case s.alt:
		// vim·less 등은 제 화면을 스스로 다시 그린다. 늘어났으면 예전 상태창 줄만 치운다
		if wasOn && rows > oldRows {
			for r := oldRows - oldBar + 1; r <= oldRows; r++ {
				fmt.Fprintf(&s.out, "\x1b7\x1b[%d;1H\x1b[0m\x1b[2K\x1b8", r)
			}
		}
		if wasOn && !s.statusOn {
			s.barsShown = false
			s.out.WriteString("\x1b7\x1b[r\x1b8")
		}
		if s.statusOn {
			s.applyRegion()
			s.drawStatus()
		}
	case s.mode == mPrompt:
		if s.ui != uiNormal || s.endRow > 0 || s.lay.folded(cols) || s.inputWidth() >= cols {
			s.settleAt = s.settleLong()
			return // 크기 변경이 멎은 뒤 한 번에 (settle)
		}
		s.refitPrompt(false)
	default:
		s.settleAt = s.settleLong()
		s.refitRunning()
	}
}

// settle 은 크기 변경이 멎은 뒤 한 번 더 맞춘다. 끌기 중에는 우리가 그리는 사이에도 터미널 크기가 또 바뀌기 때문이다.
func (s *Session) settle() {
	s.settleAt = time.Time{}
	if rows, cols, err := getWinsize(s.ttyFd); err == nil && rows > 0 && (rows != s.rows || cols != s.cols) {
		s.resize() // 놓친 신호
		return
	}
	switch {
	case s.alt || s.mode == mStartup:
		s.needStatus = true
	case s.mode == mPrompt:
		s.refitPrompt(true)
	case s.statusOn:
		// 실행 중인 프로그램이 그새 커서 아래에 그렸을 수 있으므로 지우지 않고 자리만 맞춘다
		s.out.WriteString(s.barsRoom())
		s.needRegion, s.needStatus = false, true
	}
	s.afterOutput()
}

// refitPrompt 는 프롬프트 첫 줄로 올라가 그 아래(입력 줄·예전 상태창)를 지우고 모두 다시 그린다.
func (s *Session) refitPrompt(extras bool) {
	if s.drawn {
		if up := s.promptUp(); up > 0 {
			fmt.Fprintf(&s.out, "\x1b[%dA", up)
		}
		s.out.WriteString("\r")
		if s.barsShown || s.statusOn {
			s.out.WriteString("\x1b7\x1b[r\x1b8")
		}
		s.out.WriteString(eraseBelow)
		s.barsShown = false
	}
	if s.statusOn {
		s.out.WriteString(s.barsRoom())
		s.drawStatus()
	}
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	s.renderWith(extras)
}

// inputWidth 는 프롬프트 마지막 줄과 입력을 한 줄로 쓸 때의 폭이다.
func (s *Session) inputWidth() int {
	return width.String(width.StripANSI(promptLastLine(s.prompt))) + width.String(s.buf.String())
}

// barsHeld 는 출력이 이어질 수 있는 동안(명령 실행 중) 크기가 막 바뀌어 상태창을 잠시 걷어 둔 상태인지 본다.
// 터미널은 크기를 바꿀 때 스크롤 영역도 풀기 때문에, 우리가 다시 잡기 전에 나온 출력이 상태창 줄을 밀어 올려
// 스크롤백에 찍힌 상태창이 섞인다. 멎을 때까지 비워 두면 섞일 것이 없다.
func (s *Session) barsHeld() bool {
	return !s.settleAt.IsZero() && s.mode == mRunning && !s.alt
}

// refitRunning 은 명령이 도는 중에 크기가 바뀌면 상태창을 걷고 스크롤 영역을 푼다.
// 그동안은 평소 터미널과 똑같이 흐르게 두고, 멎으면 settle 이 자리를 내고 다시 그린다.
func (s *Session) refitRunning() {
	if s.barsShown {
		s.barsShown = false
		s.out.WriteString("\x1b7\x1b[r\x1b8" + eraseBelow)
	}
	if s.statusOn {
		s.needRegion, s.needStatus = true, true
	}
}

// ---------------- 접힌 입력 줄의 첫 줄 찾기 ----------------

// layout 은 마지막으로 그린 프롬프트+입력의 글자 폭이다.
type layout struct {
	w    []uint8
	cur  int  // 커서 앞 글자 수
	cols int  // 그릴 때의 화면 폭
	nl   bool // 입력이 화면 폭에 딱 맞아 줄바꿈을 직접 보냈고 커서가 그 다음 줄에 있음
}

// rowAt 은 터미널이 줄을 폭 cols 로 다시 접었을 때 커서가 첫 줄에서 몇 줄 아래인지 돌려준다.
func (l *layout) rowAt(cols int) int {
	if cols < 2 {
		return 0
	}
	p := pos{}
	for _, w := range l.w[:l.cur] {
		p = advance(p, int(w), cols)
	}
	if l.nl {
		return p.row + 1
	}
	return norm(p, cols).row
}

// folded 는 폭 cols 에서 프롬프트+입력이 한 줄을 넘는지 본다.
func (l *layout) folded(cols int) bool {
	n := 0
	for _, w := range l.w {
		n += int(w)
	}
	return n >= cols
}

// promptUp 은 커서에서 프롬프트 첫 줄까지 올라갈 줄 수이다.
func (s *Session) promptUp() int {
	if s.lay.cols == s.cols {
		return s.curRow
	}
	switch termReflow() {
	case reflowYes:
		return s.lay.rowAt(s.cols)
	case reflowNo:
		return s.curRow
	}
	// 어느 쪽인지 모르면 적게 올라간다: 프롬프트 조각이 남을 수는 있어도 앞의 출력을 지우지는 않는다
	up := s.lay.rowAt(s.cols)
	if s.curRow < up {
		up = s.curRow
	}
	return up
}

const (
	reflowUnknown = iota
	reflowYes
	reflowNo
)

// termReflow 는 폭이 바뀔 때 터미널이 긴 줄을 다시 접는지 환경변수로 짐작한다.
func termReflow() int {
	if os.Getenv("TMUX") != "" {
		return reflowYes
	}
	if os.Getenv("STY") != "" {
		return reflowUnknown // screen: 바깥 터미널의 변수가 넘어와 있을 수 있다
	}
	vte := os.Getenv("VTE_VERSION") != "" || os.Getenv("KONSOLE_VERSION") != ""
	xterm := os.Getenv("XTERM_VERSION") != ""
	switch {
	case vte && !xterm:
		return reflowYes
	case xterm && !vte:
		return reflowNo
	}
	return reflowUnknown
}
