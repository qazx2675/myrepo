package shell

import (
	"fmt"
	"strings"
	"time"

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
	ps = append(ps, part{" │ ", statusBG})
	hint := ""
	switch {
	case s.statusMsg != "":
		ps = append(ps, part{s.statusMsg, "\x1b[1;33;48;5;236m"})
	case s.alt:
		hint = "Vim: F3 표 정렬 · F4 펴기/합치기 · F7 빈 줄 삭제 · ESC 자동 EN · " + s.krKeyHint() + " 한영"
	case s.mode == mPrompt && s.ui == uiSearch:
		hint = "기록 검색 중: ↑↓ 선택 · Enter 넣기 · ESC 취소"
	case s.mode == mPrompt && s.ui == uiPaste:
		hint = "붙여넣기 확인: y 차례로 실행 · e 한 줄로 넣기 · Esc 취소 (아무것도 실행 안 함)"
	case s.mode == mPrompt && s.ui == uiConfirm && s.confirm.suggest != "":
		hint = "대신 쓸 줄 확인: y 와 Enter 로 실행 · 그 밖은 취소"
	case s.mode == mPrompt && s.ui == uiConfirm:
		hint = "위험 명령 확인: yes 와 명령을 그대로 입력 · Enter(빈 줄) 취소"
	case s.mode == mPrompt:
		hint = s.saveHint() + s.splitHint() + "F2 도구 · " + s.krKeyHint() + " 한영" + s.jumpHint() + s.watchHint()
	case s.mode == mStartup:
		hint = "gosh 시작 중…"
	default:
		hint = s.saveHint() + s.splitHint() + "실행 중 · Ctrl+C 중단 · " + s.krKeyHint() + " 한영"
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
	return "Ctrl+Space"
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
	s.barsShown = true
	// 줄 번호 대신 화면 맨 아래에서 세어 그린다: 크기가 막 바뀌어 s.rows 가 한 발 늦어도 맨 아래에 놓인다.
	// 폭이 막 줄었을 때 줄이 넘쳐 화면을 밀지 않도록 그리는 동안 자동 줄바꿈을 끈다.
	// 줄마다 맨 아래에서 올라간다: 스크롤 영역 아래에서 \e[B 를 쓰면 영역 안으로 끌려가는 터미널(VTE)이 있다.
	s.out.WriteString("\x1b7\x1b[?7l" + toBar(s.bar()) + s.statusLine())
	for i := 0; i < s.lkN && i < len(s.lkLines); i++ {
		s.out.WriteString(toBar(s.lkN-i) + s.lkLines[i])
	}
	if !s.noWrap {
		s.out.WriteString("\x1b[?7h")
	}
	s.out.WriteString("\x1b8")
}
