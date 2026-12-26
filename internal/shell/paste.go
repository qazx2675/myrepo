package shell

import (
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"gosh/internal/width"
)

// ---------------- 붙여넣기 안전장치 ----------------
//
// 엑셀·메모장 등에서 여러 줄을 복사해 잘못 붙여넣으면 줄마다 명령으로 실행되는 것을 막는다.
//   - 여러 줄(또는 줄바꿈과 탭이 섞인 표 조각)을 붙여넣으면 바로 실행하지 않고 묻는다
//       y 차례로 실행 (줄마다 위험 명령 가드 그대로) · e 한 줄로 합쳐 입력줄에 넣기 · Esc/n/Enter 취소(기본)
//   - 한 줄 + 끝 줄바꿈은 줄바꿈만 떼어 입력줄에 넣고 Enter 는 직접 누르게 한다
//   - 터미널이 붙여넣기 표시(bracketed paste)를 보내지 않아도, 한 번에 몰려 들어온 여러 줄은 붙여넣기로 본다
//   - 명령 실행 중(정규 입력 모드)에 붙여넣은 여러 줄도 묻는다. vim·ssh 처럼 전체 화면·raw 모드 프로그램은 그대로 통과
//   - GOSH_PASTE=run 이면 예전처럼 바로 실행한다
// ssh·gossh 로 붙은 원격 셸은 그쪽 프롬프트를 볼 수 없어 보호하지 못한다 (raw 모드라 그대로 통과).

const pastePrompt = "  붙여넣기 (y 실행 · e 한 줄로 넣기 · Esc 취소): "

// pasteState 는 확인을 기다리는 붙여넣기다.
type pasteState struct {
	yAt     time.Time // 확인 창에서 y 를 누른 때
	text    string    // 줄바꿈을 \n 으로 맞춘 붙여넣은 내용
	saved   string    // 붙여넣기 전 입력줄
	cur     int       // 붙여넣기 전 커서
	at      time.Time // 마지막으로 내용이 들어온 때 (나뉘어 들어오는 큰 붙여넣기 합치기)
	running bool      // 명령 실행 중에 붙여넣음
}

func pasteRunMode() bool { return strings.EqualFold(os.Getenv("GOSH_PASTE"), "run") }

func normNL(t string) string {
	t = strings.ReplaceAll(t, "\r\n", "\n")
	return strings.ReplaceAll(t, "\r", "\n")
}

// isPasteChunk 는 붙여넣기 표시 없이 한 번에 들어온 입력이 붙여넣기로 보이는지 판단한다.
// 사람이 치면 글자가 하나씩 들어오므로, 한 덩어리에 줄이 둘 이상 있거나 탭과 줄바꿈이 함께 있으면 붙여넣기다.
// (한 줄 + 끝 Enter 는 빨리 친 것과 구분할 수 없어 그대로 둔다)
func isPasteChunk(b []byte) bool {
	if len(b) < 4 || strings.ContainsRune(string(b), 0x1b) {
		return false
	}
	t := strings.TrimRight(normNL(string(b)), "\n")
	if !strings.Contains(normNL(string(b)), "\n") {
		return false
	}
	return strings.Contains(t, "\n") || strings.Contains(t, "\t")
}

// pasteLines 는 끝 줄바꿈을 뺀 줄 목록을 돌려준다.
func pasteLines(text string) []string {
	return strings.Split(strings.TrimRight(text, "\n"), "\n")
}

// joinPaste 는 여러 줄·탭을 공백 하나로 이어 한 줄로 만든다 (호스트 목록 붙여넣기 등).
func joinPaste(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func cleanPaste(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 0x20 && r != 0x7f {
			return r
		}
		return -1
	}, normNL(text))
}

// pasteAtPrompt 는 프롬프트에서 붙여넣은 내용을 처리한다.
func (s *Session) pasteAtPrompt(text string) {
	clean := cleanPaste(text)
	if pasteRunMode() {
		s.pasteRun(clean)
		return
	}
	body := strings.TrimRight(clean, "\n")
	if !strings.Contains(body, "\n") {
		// 한 줄: 입력줄에만 넣는다. 끝 줄바꿈이 있었어도 실행은 Enter 로
		s.buf.insert(body)
		if body != clean {
			s.setStatusMsg("붙여넣은 줄은 Enter 를 눌러야 실행됩니다", 4*time.Second)
		}
		s.render()
		return
	}
	s.pst = pasteState{text: clean, saved: s.buf.String(), cur: s.buf.cur, at: time.Now()}
	s.showPaste()
}

// pasteRun 은 예전 동작: 완성된 줄들은 차례로 실행하고 마지막 조각만 편집기에 남긴다.
func (s *Session) pasteRun(clean string) {
	if !strings.Contains(clean, "\n") {
		s.buf.insert(clean)
		s.render()
		return
	}
	full := string(s.buf.r[:s.buf.cur]) + clean + string(s.buf.r[s.buf.cur:])
	i := strings.LastIndex(full, "\n")
	lines := strings.Split(full[:i], "\n")
	if all := pasteLines(full); isBlock(all) {
		s.queue = nil
		s.buf.reset()
		s.runBlock(all)
		return
	}
	// 한 줄씩 입력한 것처럼 차례로 실행한다 (브리지·가드도 줄마다 적용)
	s.queue = append(s.queue[:0], lines...)
	s.pending = full[i+1:]
	s.pastedTail = s.pending != ""
	s.runQueued()
}

// pastePreview 는 확인 패널 내용(머리줄 + 처음 3줄)이다.
func (s *Session) pastePreview() string {
	lines := pasteLines(s.pst.text)
	var b strings.Builder
	what := ""
	if strings.Contains(s.pst.text, "\t") {
		what = " · 탭이 있어 엑셀·표 데이터로 보입니다"
	}
	fmt.Fprintf(&b, "\x1b[1;30;43m[붙여넣기]\x1b[0m \x1b[1;33m%d줄을 붙여넣었습니다 · 아직 실행 안 함%s\x1b[0m\r\n", len(lines), what)
	maxW := s.cols - 6
	if maxW < 20 {
		maxW = 20
	}
	for i, l := range lines {
		if i == 3 {
			fmt.Fprintf(&b, "\x1b[2m    … 외 %d줄\x1b[0m\r\n", len(lines)-3)
			break
		}
		// 탭(칸 구분)은 흐린 | 로 보여 준다
		cells := strings.Split(l, "\t")
		for j := range cells {
			cells[j] = width.Truncate(cells[j], maxW)
		}
		shown := strings.Join(cells, "\x1b[2m | \x1b[0m")
		if width.String(strings.Join(cells, " | ")) > maxW {
			shown = width.Truncate(strings.Join(cells, " | "), maxW)
		}
		fmt.Fprintf(&b, "\x1b[2m%3d\x1b[0m %s\r\n", i+1, shown)
	}
	return b.String()
}

func (s *Session) showPaste() {
	if s.drawn {
		s.renderWith(false)
		s.moveToEnd()
		s.out.WriteString("\r\n")
	}
	s.out.WriteString(s.pastePreview())
	s.mode = mPrompt
	s.ui = uiPaste
	s.needStatus = true
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	s.render()
}

// pasteMore 는 나뉘어 들어온 붙여넣기 뒷부분을 합친다.
func (s *Session) pasteMore(text string) {
	s.pst.text += cleanPaste(text)
	s.pst.at = time.Now()
	s.showPaste()
}

// pasteKey 는 붙여넣기 확인 중 키를 처리한다.
func (s *Session) pasteKey(k key) {
	switch {
	case k.kind == kRune && (k.r == 'y' || k.r == 'Y'):
		s.endPaste()
		s.out.WriteString("\x1b[2m[붙여넣기] 차례로 실행합니다\x1b[0m\r\n")
		s.redrawPrompt()
		s.buf.set(s.pst.saved)
		s.buf.cur = s.pst.cur
		s.pst.yAt = time.Now()
		s.pasteRun(s.pst.text)
	case k.kind == kRune && (k.r == 'e' || k.r == 'E' || k.r == 'j' || k.r == 'J'):
		s.endPaste()
		s.redrawPrompt()
		s.buf.set(s.pst.saved)
		s.buf.cur = s.pst.cur
		s.buf.insert(joinPaste(s.pst.text))
		s.setStatusMsg("한 줄로 넣었습니다. 확인 후 Enter 로 실행", 4*time.Second)
		s.render()
	case k.kind == kRune && (k.r == 'n' || k.r == 'N'), k.kind == kEsc, k.kind == kEnter,
		k.kind == kCtrl && (k.r == 'c' || k.r == 'g'):
		s.endPaste()
		s.out.WriteString("\x1b[33m[붙여넣기] 취소했습니다 (아무것도 실행하지 않음)\x1b[0m\r\n")
		s.redrawPrompt()
		s.buf.set(s.pst.saved)
		s.buf.cur = s.pst.cur
		s.render()
	case k.kind == kPaste:
		s.pasteMore(k.text)
	default:
		s.out.WriteString("\a")
	}
}

func (s *Session) endPaste() {
	s.renderWith(false)
	s.moveToEnd()
	s.out.WriteString("\r\n")
	s.ui = uiNormal
	s.needStatus = true
}

// ---------------- 실행 중 붙여넣기 ----------------

// canonicalInput 은 지금 포그라운드 프로그램이 줄 단위(정규) 입력을 받는지 본다.
// vim·less·ssh 등 raw 모드 프로그램이면 false.
func (s *Session) canonicalInput() bool {
	t, err := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS)
	return err == nil && t.Lflag&unix.ICANON != 0 && !s.alt
}

// pasteWhileRunning 은 명령 실행 중 붙여넣은 여러 줄을 붙잡고 묻는다. 붙잡았으면 true.
func (s *Session) pasteWhileRunning(text string) bool {
	clean := cleanPaste(text)
	if pasteRunMode() || !s.canonicalInput() || !strings.Contains(strings.TrimRight(clean, "\n"), "\n") {
		return false
	}
	if s.pst.running && time.Since(s.pst.at) < 300*time.Millisecond {
		s.pst.text += clean
		s.pst.at = time.Now()
	} else {
		s.pst = pasteState{text: clean, at: time.Now(), running: true}
	}
	n := len(pasteLines(s.pst.text))
	s.setStatusMsg(fmt.Sprintf("실행 중에 %d줄을 붙여넣었습니다 — y 보내기 · 다른 키 버리기", n), time.Hour)
	return true
}

// runPasteKey 는 실행 중 붙여넣기 확인 키를 처리한다. 처리했으면 true.
func (s *Session) runPasteKey(k key) bool {
	if !s.pst.running {
		return false
	}
	if k.kind == kPaste {
		return false // 이어 들어온 붙여넣기는 pasteWhileRunning 이 합친다
	}
	text := s.pst.text
	s.pst = pasteState{}
	s.setStatusMsg("", 0)
	if k.kind == kRune && (k.r == 'y' || k.r == 'Y') {
		n := len(pasteLines(text))
		if foreground(s.ptmFd) == s.shellPid {
			// 셸이 다음 프롬프트를 내기 직전: 프롬프트에서 한 줄씩 실행 (가드 그대로)
			if isBlock(pasteLines(text)) {
				s.setStatusMsg("블록(if·foreach)은 프롬프트가 뜬 뒤에 다시 붙여넣으십시오 (실행하지 않음)", 5*time.Second)
				return true
			}
			s.queue = append(s.queue, pasteLines(text)...)
			s.setStatusMsg(fmt.Sprintf("붙여넣은 %d줄을 프롬프트에서 차례로 실행합니다", n), 3*time.Second)
			return true
		}
		// 지금 실행 중인 프로그램(예: cat > 파일)이 받는다
		s.setStatusMsg(fmt.Sprintf("붙여넣은 %d줄을 실행 중인 프로그램에 보냈습니다", n), 3*time.Second)
		s.writePTY([]byte(text))
		return true
	}
	s.setStatusMsg("붙여넣기를 버렸습니다 (아무것도 보내지 않음)", 4*time.Second)
	return true
}
