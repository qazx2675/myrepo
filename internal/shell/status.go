package shell

import (
	"fmt"
	"strings"
	"time"

	"gosh/internal/hl"
	"gosh/internal/width"
)

const statusBG = "\x1b[0;48;5;236;38;5;252m"

type part struct{ text, style string }

// statusParts 는 상태바 왼쪽 내용을 만든다.
func (s *Session) statusParts() []part {
	var ps []part
	switch {
	case s.imeSys:
		ps = append(ps, part{"[IME:SYS]", "\x1b[1;30;46m"})
	case s.kr:
		ps = append(ps, part{"[KR]", "\x1b[1;30;43m"})
	default:
		ps = append(ps, part{"[EN]", "\x1b[1;30;42m"})
	}
	if s.kr && s.mode != mPrompt && s.ham.Composing() {
		ps = append(ps, part{" 조합:" + s.ham.Preedit() + " ", "\x1b[4;1;33;48;5;236m"})
	}
	if s.hlf.Active() {
		ps = append(ps, part{" hl:", statusBG})
		for i, w := range s.hlf.Words() {
			if i >= 6 {
				ps = append(ps, part{fmt.Sprintf(" +%d", len(s.hlf.Words())-6), statusBG})
				break
			}
			ps = append(ps, part{" ", statusBG}, part{w, hl.Color(i)})
		}
	}
	ps = append(ps, part{" │ ", statusBG})
	hint := ""
	switch {
	case s.statusMsg != "":
		ps = append(ps, part{s.statusMsg, "\x1b[1;33;48;5;236m"})
	case s.alt:
		hint = "Vim: F1 치트시트 · ESC 자동 EN · " + s.krKeyHint() + " 한영"
	case s.mode == mPrompt && s.ui == uiSearch:
		hint = "검색 중: ↑↓ 선택 · Enter 넣기 · ESC 취소"
	case s.mode == mPrompt && s.ui == uiConfirm:
		hint = "위험 명령 확인: yes 입력 시 실행"
	case s.mode == mPrompt:
		hint = "→ 제안 수락 · ^R 검색 · F2 도움 · " + s.krKeyHint() + " 한영"
	case s.mode == mStartup:
		hint = "gosh 시작 중…"
	default:
		hint = "실행 중 · ^C 중단 · " + s.krKeyHint() + " 한영"
	}
	if hint != "" {
		ps = append(ps, part{hint, statusBG + "\x00hint"})
	}
	return ps
}

func (s *Session) krKeyHint() string {
	if s.imeEnvHint != "" {
		return "F9" // 시스템 IME 가 Ctrl+Space 를 가져갈 수 있다
	}
	return "^Space"
}

// statusLine 은 상태바 한 줄 전체(제어열 포함)를 만든다.
func (s *Session) statusLine() string {
	cols := s.cols - 1
	if cols < 10 {
		cols = 10
	}
	right := fmt.Sprintf(" %s@%s %s ", s.user, s.host, time.Now().Format("15:04"))
	rw := width.String(right)
	avail := cols - rw
	if avail < 10 {
		right, rw, avail = "", 0, cols
	}
	var b strings.Builder
	b.WriteString(statusBG)
	used := 0
	for _, p := range s.statusParts() {
		t := p.text
		if strings.HasSuffix(p.style, "\x00hint") {
			// 안내는 " · " 단위로 들어가는 만큼만
			p.style = strings.TrimSuffix(p.style, "\x00hint")
			items := strings.Split(t, " · ")
			t = ""
			for _, it := range items {
				c := it
				if t != "" {
					c = t + " · " + it
				}
				if used+width.String(c) > avail {
					break
				}
				t = c
			}
		}
		tw := width.String(t)
		if used+tw > avail {
			t = width.Truncate(t, avail-used)
			tw = width.String(t)
		}
		if tw == 0 {
			break
		}
		b.WriteString(p.style)
		b.WriteString(t)
		b.WriteString(statusBG)
		used += tw
	}
	b.WriteString(strings.Repeat(" ", avail-used))
	b.WriteString("\x1b[38;5;245m")
	b.WriteString(right)
	b.WriteString("\x1b[0m")
	return b.String()
}

// drawStatus 는 최하단 줄에 상태바를 그린다. 커서·글자색은 DECSC/DECRC 로 보존한다.
func (s *Session) drawStatus() {
	if !s.statusOn {
		return
	}
	fmt.Fprintf(&s.out, "\x1b7\x1b[%d;1H%s\x1b8", s.rows, s.statusLine())
}
