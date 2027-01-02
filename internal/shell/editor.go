package shell

import (
	"fmt"
	"gosh/internal/sshjump"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
	"strings"
	"unicode/utf8"

	"gosh/internal/autostart"
	"gosh/internal/bridge"
	"gosh/internal/guard"
	"gosh/internal/hangul"
	"gosh/internal/history"
	"gosh/internal/width"
)

const hlHint = "실제로 사용하는 툴/스크립트/호스트 텍스트는 색상으로 강조됨"

type searchState struct {
	skip    string // 이번 검색에서 뺄 줄 (방금 친 ghist)
	query   lineBuf
	sel     int
	results []history.Match
	saved   string
}

type confirmState struct {
	line    string
	why     string
	suggest string // 있으면 [y/N] 질문이고, y 일 때 line 대신 이 줄을 실행한다
	buf     lineBuf
}

// ---------------- 입력 ----------------

func (s *Session) handleInput(b []byte) {
	if s.sp.bypass {
		s.writePTY(b) // 나눈 화면이 한영·붙여넣기를 직접 다룬다
		return
	}
	// 붙여넣기 표시 없이 한 번에 몰려 들어온 여러 줄은 붙여넣기로 본다 (안전장치)
	if !s.keys.pasting && len(s.keys.pend) == 0 && s.mode != mStartup {
		if s.mode == mPrompt && s.ui == uiPaste && time.Since(s.pst.at) < 300*time.Millisecond &&
			!strings.ContainsRune(string(b), 0x1b) && len(b) > 1 {
			s.pasteMore(string(b))
			return
		}
		if isPasteChunk(b) && (s.mode == mPrompt || s.canonicalInput()) {
			s.handleKey(key{kind: kPaste, text: string(b), raw: string(b)})
			return
		}
	}
	for _, k := range s.keys.feed(b) {
		s.handleKey(k)
	}
}

func (s *Session) handleKey(k key) {
	if !s.pst.yAt.IsZero() { // 붙여넣기 확인에 습관처럼 친 y+Enter 의 Enter 는 삼킨다
		at := s.pst.yAt
		s.pst.yAt = time.Time{}
		if k.kind == kEnter && time.Since(at) < 500*time.Millisecond {
			return
		}
	}
	if k.kind == kRune && k.r >= 0x80 && hangul.IsHangul(k.r) && !s.imeSys {
		// 시스템 IME 가 완성형 한글을 보내고 있다 → 자체 오토마타를 끄고 배지만 바꾼다
		s.imeSys = true
		if s.kr {
			s.flushPreedit()
			s.kr = false
		}
		s.needStatus = true
	}
	if k.kind == kCtrlSpace || (k.kind == kFn && k.n == 9) {
		s.toggleKR()
		return
	}
	if s.splitScroll(k) {
		return
	}
	switch s.mode {
	case mPrompt:
		s.promptKey(k)
	case mStartup:
		s.typeahead = append(s.typeahead, k.raw...)
	default:
		s.runningKey(k)
	}
	s.afterOutput()
}

func (s *Session) toggleKR() {
	if s.kr {
		s.flushPreedit()
		s.kr = false
	} else {
		s.kr = true
		s.imeSys = false
	}
	s.needStatus = true
	if s.mode == mPrompt {
		s.render()
	}
}

// flushPreedit 는 조합 중인 글자를 확정한다 (프롬프트면 버퍼에, 실행 중이면 PTY 로).
func (s *Session) flushPreedit() {
	if !s.ham.Composing() {
		return
	}
	if s.mode == mPrompt {
		t := s.ham.Flush()
		switch s.ui {
		case uiSearch:
			s.search.query.insert(t)
		case uiConfirm:
			s.confirm.buf.insert(t)
		default:
			s.buf.insert(t)
		}
		return
	}
	s.flushPreeditPTY()
}

func (s *Session) flushPreeditPTY() {
	if t := s.ham.Flush(); t != "" {
		s.toShell([]byte(t))
	}
	s.needStatus = true
}

// runningKey 는 명령 실행 중 키 입력을 처리한다 (기본은 그대로 PTY 로).
func (s *Session) runningKey(k key) {
	if k.kind == kCtrl && k.r == 'c' {
		s.sp.intr = true
	}
	if s.watchKey(k) {
		return
	}
	if s.runPasteKey(k) {
		return
	}
	if k.kind == kPaste && s.pasteWhileRunning(k.text) {
		return
	}
	s.dropQueueOnKey(k)
	if s.kr {
		if k.kind == kRune && k.r < 0x80 {
			if c, ok := s.ham.Feed(k.r); ok {
				if c != "" {
					s.toShell([]byte(c))
				}
				s.needStatus = true
				return
			}
		}
		if k.kind == kBackspace && s.ham.Composing() {
			s.ham.Backspace()
			s.needStatus = true
			return
		}
		s.flushPreeditPTY()
	}
	if k.kind == kEsc && s.kr {
		// Vim 등에서 ESC → 자동 영문 복귀
		s.kr = false
		s.needStatus = true
	}
	raw := k.raw
	if k.kind == kPaste {
		raw = "\x1b[200~" + k.text + "\x1b[201~"
		if !s.alt {
			raw = k.text
		}
	}
	if !s.toShell([]byte(raw)) {
		s.trackRaw(k)
	}
}

// trackRaw 는 명령 실행 중(정규 모드)에 미리 친 글자를 기억한다.
// 프롬프트가 오면 PTY 입력 대기열을 비우고 그 글자를 편집기로 옮긴다.
func (s *Session) trackRaw(k key) {
	t, err := unix.IoctlGetTermios(s.ptmFd, unix.TCGETS)
	if err != nil || t.Lflag&unix.ICANON == 0 || s.alt {
		s.rawTyped = s.rawTyped[:0]
		return
	}
	switch k.kind {
	case kRune:
		s.rawTyped = append(s.rawTyped, k.r)
	case kBackspace:
		if n := len(s.rawTyped); n > 0 {
			s.rawTyped = s.rawTyped[:n-1]
		}
	case kPaste:
		if strings.ContainsAny(k.text, "\r\n") {
			s.rawTyped = s.rawTyped[:0]
		} else {
			s.rawTyped = append(s.rawTyped, []rune(k.text)...)
		}
	default:
		s.rawTyped = s.rawTyped[:0]
	}
}

// toShell 은 셸이 포그라운드(명령 사이)이면 잠시 모아 두었다가 프롬프트가 오면 편집기로 넣는다.
func (s *Session) toShell(b []byte) bool {
	if s.promptOK && !s.alt && s.mode == mRunning && !s.hidden &&
		foreground(s.ptmFd) == s.shellPid && !strings.HasSuffix(string(s.tail), "? ") {
		s.typeahead = append(s.typeahead, b...)
		return true
	}
	s.flushTypeahead()
	s.writePTY(b)
	return false
}

// flushTypeahead 는 모아 둔 입력을 셸로 보내고, 정규 모드 글자는 rawTyped 로 기억한다.
func (s *Session) flushTypeahead() {
	if len(s.typeahead) == 0 {
		return
	}
	var kp keyParser
	for _, k := range kp.feed(s.typeahead) {
		s.trackRaw(k)
	}
	s.writePTY(s.typeahead)
	s.typeahead = nil
}

// promptKey 는 프롬프트 편집 중 키 입력을 처리한다.
func (s *Session) promptKey(k key) {
	switch s.ui {
	case uiSearch:
		s.searchKey(k)
		return
	case uiConfirm:
		s.confirmKey(k)
		return
	case uiPaste:
		s.pasteKey(k)
		return
	}
	if s.lkJumpKey(k) {
		return
	}
	if k.kind != kEsc {
		s.escAt = time.Time{}
	}
	// 한글 조합
	if s.kr && k.kind == kRune && k.r < 0x80 {
		if c, ok := s.ham.Feed(k.r); ok {
			s.buf.insert(c)
			s.navIdx = -1
			s.render()
			return
		}
	}
	if k.kind == kBackspace && s.ham.Composing() {
		s.ham.Backspace()
		s.render()
		return
	}
	if s.ham.Composing() {
		s.buf.insert(s.ham.Flush())
	}
	b := &s.buf
	switch k.kind {
	case kRune:
		b.insert(string(k.r))
		s.navIdx = -1
	case kPaste:
		s.pasteAtPrompt(k.text)
		return
	case kEnter:
		s.accept()
		return
	case kBackspace:
		b.backspace()
	case kDelete:
		b.del()
	case kLeft:
		b.left()
	case kRight:
		if b.atEnd() && s.ghost != "" {
			b.insert(s.ghost)
		} else {
			b.right()
		}
	case kHome:
		b.home()
	case kEnd:
		// End 는 줄 끝으로만 간다. 회색 제안은 → 로만 넣는다 (csh 처럼 예측 가능하게)
		b.end()
	case kCtrlLeft:
		b.wordLeft()
	case kCtrlRight:
		if b.atEnd() && s.ghost != "" {
			b.insert(ghostWord(s.ghost))
		} else {
			b.wordRight()
		}
	case kUp:
		s.histNav(-1)
	case kDown:
		s.histNav(1)
	case kTab:
		// Tab 은 언제나 csh 처럼 파일·명령 이름 완성. 회색 제안(예전 명령)은 넣지 않는다
		s.complete()
		return
	case kAltBackspace:
		b.killWordAltBack()
	case kEsc:
		if s.kr {
			s.kr = false
			s.needStatus = true
		}
		s.navIdx = -1
		// csh(set filec) 처럼 Esc 두 번 = 이름 완성
		if !s.escAt.IsZero() && time.Since(s.escAt) < time.Second {
			s.escAt = time.Time{}
			s.lkDisarm()
			s.complete()
			return
		}
		s.escAt = time.Now()
		s.lkArm()
		s.render()
		return
	case kFn:
		switch k.n {
		case 1, 2:
			s.showHelp()
			return
		case 3:
			if s.ui == uiNormal {
				s.toggleJump()
				return
			}
		case 4:
			if s.ui == uiNormal {
				s.toggleWatch()
				return
			}
		}
	case kAlt:
		switch k.r {
		case 'b', 'B':
			b.wordLeft()
		case 'f', 'F':
			if b.atEnd() && s.ghost != "" {
				b.insert(ghostWord(s.ghost))
			} else {
				b.wordRight()
			}
		case 'd':
			i := b.cur
			b.wordRight()
			b.r = append(b.r[:i], b.r[b.cur:]...)
			b.cur = i
		case '.', '_':
			if n := len(s.hist.Entries); n > 0 {
				b.insert(lastArg(s.hist.Entries[n-1]))
			}
		case 'p', 'P':
			// tcsh Esc-p 처럼: 지금 친 앞부분으로 시작하는 기록 찾기
			s.histNavPrefix(-1)
		case 'n', 'N':
			s.histNavPrefix(1)
		}
	case kCtrl:
		switch k.r {
		case 'a':
			b.home()
		case 'e':
			b.end()
		case 'b':
			b.left()
		case 'f':
			if b.atEnd() && s.ghost != "" {
				b.insert(s.ghost)
			} else {
				b.right()
			}
		case 'p':
			s.histNav(-1)
		case 'n':
			s.histNav(1)
		case 'k':
			b.killToEnd()
		case 'u':
			b.killToStart()
		case 'w':
			b.killWordBack()
		case 'y':
			b.yank()
		case 'h':
			b.backspace()
		case 'd':
			if b.empty() {
				// 빈 줄의 Ctrl+D → 셸에 EOF (csh 종료 또는 ignoreeof 안내)
				s.finishLine()
				s.mode = mRunning
				s.writePTY([]byte{4})
				return
			}
			if b.atEnd() {
				// tcsh 처럼: 줄 끝 Ctrl+D = 완성 후보 목록
				s.listOnly()
				return
			}
			b.del()
		case 'c':
			s.cancelLine("^C")
			return
		case 'g':
			s.cancelLine("")
			return
		case 'l':
			s.clearScreen()
			return
		case 'r':
			s.startSearch()
			return
		case 't':
			if b.cur > 0 && b.cur < len(b.r) {
				b.r[b.cur-1], b.r[b.cur] = b.r[b.cur], b.r[b.cur-1]
				b.cur++
			}
		case 'z':
			// 프롬프트에서는 무시
		}
	}
	s.render()
}

// histNav 는 ↑↓ (Ctrl+P/N): csh·tcsh 처럼 친 글자와 상관없이 바로 앞·뒤 명령으로 간다.
func (s *Session) histNav(dir int) {
	if s.navIdx < 0 || s.navPrefix != "" {
		s.navIdx = -1
	}
	s.histWalk(dir, false)
}

// histNavPrefix 는 Alt+P/N (tcsh Esc-p/Esc-n): 지금 친 앞부분으로 시작하는 기록만 찾는다.
func (s *Session) histNavPrefix(dir int) {
	s.histWalk(dir, true)
}

func (s *Session) histWalk(dir int, prefix bool) {
	e := s.hist.Entries
	if s.navIdx < 0 {
		s.navPrefix = ""
		if prefix {
			s.navPrefix = s.buf.String()
		}
		s.navSaved = s.buf.String()
		s.navIdx = len(e)
	}
	i := s.navIdx
	for {
		i += dir
		if i < 0 {
			return
		}
		if i >= len(e) {
			s.navIdx = len(e)
			s.buf.set(s.navSaved)
			return
		}
		if strings.HasPrefix(e[i], s.navPrefix) && (s.navPrefix == "" || e[i] != s.buf.String()) {
			s.navIdx = i
			s.buf.set(e[i])
			return
		}
	}
}

// runQueued 는 붙여넣기 대기열의 다음 줄을 편집기에 넣고 실행한다.
func (s *Session) runQueued() bool {
	if len(s.queue) == 0 {
		return false
	}
	l := s.queue[0]
	s.queue = s.queue[1:]
	s.buf.set(l)
	s.render()
	s.accept()
	return true
}

func (s *Session) guardOn() bool {
	switch s.cfg.Guard {
	case "off":
		return false
	case "all":
		return true
	}
	return isRoot()
}

// accept 는 Enter: 줄을 확정해 실행한다.
func (s *Session) accept() {
	line := s.buf.String()
	s.ghost = ""
	s.finishLine()
	s.mode = mRunning
	s.out.WriteString("\x1b[?2004l")
	s.runLine(line)
}

func (s *Session) runLine(line string) {
	if s.refuseCtl(line) {
		s.redrawPrompt()
		return
	}
	trim := strings.TrimSpace(line)
	if trim != "" {
		if err := s.hist.Add(line); err != nil {
			s.dbg("history: %v", err)
		}
	}
	if s.pasteLeft() && interactiveSSH(trim) {
		// ssh 뒤의 줄은 그 서버에서 실행할 내용일 수 있다. 접속이 끝난 뒤 로컬에서 실행하지 않는다
		s.dropQueue("ssh 접속 줄 뒤의 내용이라")
	}
	if f := strings.Fields(trim); len(f) > 0 && !s.aliases["lk"] && lkMixed(trim) {
		// lk 는 gosh 기능이라 csh 에 보내면 lk 는 실패하고 뒤 명령만 지금 폴더에서 실행된다
		s.out.WriteString("\x1b[33m[lk] lk 는 다른 명령과 한 줄에 쓸 수 없습니다. 아무것도 실행하지 않았습니다\x1b[0m\r\n")
		s.redrawPrompt()
		return
	} else if len(f) > 0 && f[0] == "lk" && !strings.ContainsAny(trim, "|><;&`") {
		// lk 바로가기: 이동이면 csh 에 cd 를 보내고, 나머지(등록·목록·삭제)는 gosh 가 처리
		if cmd := s.lkCommand(f[1:]); cmd != "" {
			s.dispatch(cmd)
			return
		}
		s.redrawPrompt()
		return
	}
	if cmd, host, why := s.minLine(trim); why != "" {
		s.out.WriteString("\x1b[33m[gosh] " + why + "\x1b[0m\r\n")
		s.redrawPrompt()
		return
	} else if cmd != "" {
		s.runMin(cmd, host)
		return
	}
	s.asked = false
	if s.builtin(trim) {
		if s.asked {
			return
		}
		s.redrawPrompt()
		s.openRequestedSearch(trim)
		return
	}
	// vim 멈춤은 일반 사용자도 겪으므로 guardOn()(기본 root) 과 상관없이 off 만 아니면 본다
	if s.cfg.Guard != "off" {
		if why, suggest := guard.CheckVim(trim); why != "" {
			s.blockVim(line, why, suggest)
			return
		}
	}
	if trim != "" && (s.guardOn() || strings.HasPrefix(trim, "sudo ")) && s.cfg.Guard != "off" {
		if why := guard.Check(trim); why != "" {
			s.startConfirm(line, why)
			return
		}
	}
	s.dispatch(line)
}

// blockVim 은 줄을 실행하지 않는다. 대신 쓸 줄이 있으면 실행할지 묻고, 없으면 친 줄을 편집기에 남긴다.
func (s *Session) blockVim(line, why, suggest string) {
	if suggest == "" {
		s.out.WriteString("\x1b[33m[GUARD] 실행하지 않았습니다: " + why + "\x1b[0m\r\n")
		s.out.WriteString("\x1b[33m[GUARD] 그래도 실행하려면 vim 앞에 \\ 를 붙이세요 (\\vim)\x1b[0m\r\n")
	}
	// 붙여넣은 나머지 줄이 막은 줄 뒤에 실행되지 않게 버린다
	n := len(s.queue)
	if s.pending != "" {
		n++
	}
	if n > 0 {
		s.out.WriteString("\x1b[33m[GUARD] 붙여넣은 나머지 " + fmt.Sprint(n) + "줄도 실행하지 않았습니다\x1b[0m\r\n")
		s.queue, s.pending = nil, ""
	}
	if suggest != "" {
		s.confirm = confirmState{line: line, why: why, suggest: suggest}
		s.out.WriteString("\x1b[33m[GUARD] " + why + " '" + suggest + "' 로 할까요? [y/N]\x1b[0m\r\n")
		s.confirmRedraw()
		return
	}
	s.redrawPrompt()
	if s.mode == mPrompt {
		s.buf.set(line)
		s.render()
	} else {
		s.pending, s.pendFront = line, false // 다음 프롬프트에서 돌려 놓는다
	}
}

// dispatch 는 bash 브리지 변환 뒤 하위 셸로 보낸다.
func (s *Session) dispatch(line string) {
	if s.refuseCtl(line) {
		s.redrawPrompt()
		return
	}
	if s.pasteLeft() && interactiveSSH(line) {
		// ssh 뒤의 줄은 그 서버에서 실행할 내용일 수 있다. 접속이 끝난 뒤 로컬에서 실행하지 않는다
		s.dropQueue("ssh 접속 줄 뒤의 내용이라")
	}
	send := line
	r := bridge.Convert(line)
	if r.Kind == bridge.Bash {
		if n := shadowedVar(line, s.setVars); n != "" {
			s.out.WriteString("\x1b[33m[bridge] 실행하지 않았습니다: $" + n + " 은 set 으로 만든 csh 변수라 bash 에서는 같은 값이 아닙니다. bash 문법을 빼거나 setenv 로 만드십시오\x1b[0m\r\n")
			s.dropQueue("막은 줄 뒤에 이어진 내용이라")
			s.redrawPrompt()
			return
		}
	}
	if r.Kind != bridge.Unchanged || (r.Note != "" && r.Line != line) {
		s.out.WriteString("\x1b[2;36m[bridge] " + r.Note + ": " + r.Line + "\x1b[0m\r\n")
		send = r.Line
	}
	handoff := s.sshHandoff(send)
	typed := send
	watchHost, watch := autostart.SSHTarget(send)
	if r, host := s.sshRewrite(send); host != "" {
		s.out.WriteString("\x1b[2;36m[gosh] " + host + " 에서도 gosh 로 이어 갑니다 (NFS 에 닿지 않으면 평소 셸 · 끄기 setenv GOSH_SSH_AUTO off)\x1b[0m\r\n")
		send = r
	}
	send = s.jumpWrap(send)
	if f := strings.Fields(send); len(f) >= 2 && f[0] == "unset" {
		// bash 습관: unset 으로 환경변수를 지우려 했을 수 있다 (csh unset 은 셸 변수만)
		for _, v := range f[1:] {
			if _, ok := os.LookupEnv(v); ok || s.envSet[v] {
				s.out.WriteString("\x1b[2;36m[gosh] unset 은 셸 변수만 지웁니다. 환경변수 " + v + " 도 지우려면: unsetenv " + v + "\x1b[0m\r\n")
				break
			}
		}
	}
	if s.hlLoadSaved() { // 프롬프트가 뜬 뒤 다른 창·다른 서버에서 바꾼 hl 목록을 이 명령부터
		s.refreshHL()
	}
	if h := s.hlLsHeader(send); h != "" {
		s.out.WriteString(h)
	}
	if len(send) > 4000 {
		s.out.WriteString("\x1b[33m[gosh] 한 줄이 4000바이트를 넘어 터미널 입력 한도에서 잘릴 수 있습니다\x1b[0m\r\n")
	}
	s.echo = []byte(send + "\r\n")
	if handoff {
		s.handOff()
	}
	if f := strings.Fields(send); len(f) >= 1 && len(f) <= 2 && (f[0] == "exit" || f[0] == "logout") {
		s.exiting = true
		s.exitAt = time.Time{}
		s.exitBuf.Reset()
	}
	s.updateKnown(send)
	s.hlBeforeRun(send)
	s.sp.bypass = splitLine(line)
	s.workStart(line)
	if watch && !s.aliases["ssh"] {
		s.watchStart(typed, watchHost, false)
	}
	s.writePTY([]byte(send + "\n"))
}

// updateKnown 은 사용자가 alias 를 정의하면 명령 강조용 목록에 넣는다.
func (s *Session) updateKnown(line string) {
	// setenv 로 만든 환경변수 이름 (unset 안내용)
	for _, seg := range strings.Split(line, ";") {
		if g := strings.Fields(seg); len(g) >= 2 {
			switch g[0] {
			case "setenv":
				if s.envSet == nil {
					s.envSet = map[string]bool{}
				}
				s.envSet[g[1]] = true
			case "unsetenv":
				delete(s.envSet, g[1])
			}
			if g[1] == sshjump.EnvName && (g[0] == "setenv" || g[0] == "unsetenv") {
				// 사용자가 precmd 를 따로 쓰면 프롬프트마다 알려 주지 않으므로 친 줄로도 따라간다
				s.jumpVal = ""
				if g[0] == "setenv" && len(g) >= 3 {
					s.jumpVal = strings.Trim(g[2], `"'`)
					s.jumpOff = false // 직접 setenv 하면 켜려는 뜻
				}
			}
		}
	}
	s.trackSet(line)
	f := strings.Fields(line)
	if len(f) >= 2 && f[0] == "alias" {
		s.aliases[f[1]] = true
	}
	if len(f) >= 2 && f[0] == "unalias" {
		delete(s.aliases, f[1])
	}
}

func (s *Session) cancelLine(mark string) {
	s.flushPreedit()
	s.ghost = ""
	s.renderWith(false)
	if mark != "" {
		s.out.WriteString("\x1b[2m" + mark + "\x1b[0m")
	}
	s.moveToEnd()
	s.out.WriteString("\r\n")
	s.redrawPrompt()
}

// redrawPrompt 는 마지막 프롬프트를 새 줄에 다시 찍고 빈 편집기를 연다.
func (s *Session) redrawPrompt() {
	// csh 로 보내지 않고 gosh 가 끝낸 줄이다. 남은 붙여넣기가 나중에 다른 폴더에서 실행되지 않게 버린다
	s.dropQueue("gosh 가 직접 처리한 줄 뒤의 내용이라")
	if !s.promptOK {
		s.mode = mRunning
		s.writePTY([]byte("\n"))
		return
	}
	s.out.Write(s.prompt)
	s.mode = mPrompt
	s.ui = uiNormal
	s.needStatus = true
	s.buf.reset()
	s.navIdx = -1
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	s.out.WriteString("\x1b[?2004h")
	s.render()
}

func (s *Session) clearScreen() {
	s.out.WriteString(s.barsErase() + "\x1b[H\x1b[2J") // 상태창이 스크롤백에 남지 않게 먼저 걷는다
	if s.statusOn {
		s.applyRegion()
		s.drawStatus()
	}
	s.out.WriteString("\x1b[H")
	saved := s.buf
	s.redrawPrompt()
	s.buf = saved
	s.render()
}

// ---------------- 위험 명령 확인 ----------------

func (s *Session) startConfirm(line, why string) {
	s.confirm = confirmState{line: line, why: why}
	s.showConfirm()
}

// confirmPrompt 는 위험 명령 확인 입력 줄의 앞머리이다.
const confirmPrompt = "  입력 (Enter=취소): "

func (s *Session) showConfirm() {
	s.out.WriteString("\x1b[1;97;41m[GUARD]\x1b[0m \x1b[1;31m위험 명령: " + s.confirm.why + "\x1b[0m\r\n")
	s.out.WriteString("\x1b[1;33m  실행하려면 그대로 입력하세요:\x1b[0m \x1b[1myes " + strings.TrimSpace(s.confirm.line) + "\x1b[0m\r\n")
	s.confirmRedraw()
}

func (s *Session) confirmRedraw() {
	s.mode = mPrompt
	s.ui = uiConfirm
	s.needStatus = true
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	s.render()
}

func (s *Session) confirmKey(k key) {
	b := &s.confirm.buf
	switch k.kind {
	case kRune:
		b.insert(string(k.r))
	case kBackspace:
		b.backspace()
	case kEnter:
		ans := strings.TrimSpace(b.String())
		var ok, cancel bool
		var msg string
		if s.confirm.suggest != "" {
			ok = ans == "y" || ans == "Y" || ans == "ㅛ" // 한글 자판의 y
			cancel = !ok
		} else {
			ok, cancel, msg = guard.ConfirmAnswer(s.confirm.line, ans)
		}
		s.renderWith(false)
		s.moveToEnd()
		s.out.WriteString("\r\n")
		if !ok && !cancel {
			s.out.WriteString("\x1b[33m  [GUARD] " + msg + " (고쳐서 다시 Enter · 빈 줄 Enter 나 ESC 는 취소)\x1b[0m\r\n")
			s.confirmRedraw()
			return
		}
		s.ui = uiNormal
		s.needStatus = true
		if ok {
			s.mode = mRunning
			s.out.WriteString("\x1b[?2004l")
			run := s.confirm.line
			if sg := s.confirm.suggest; sg != "" {
				run = sg
				if err := s.hist.Add(sg); err != nil {
					s.dbg("history: %v", err)
				}
			}
			if strings.HasPrefix(s.confirm.suggest, "save -f ") && strings.HasPrefix(s.confirm.line, "save ") {
				if s.asked = false; s.builtin(run) && !s.asked {
					s.redrawPrompt()
				}
				return
			}
			s.dispatch(run)
			return
		}
		s.out.WriteString("\x1b[33m[GUARD] 취소했습니다\x1b[0m\r\n")
		if len(s.queue) > 0 {
			s.out.WriteString("\x1b[33m[GUARD] 붙여넣은 나머지 " + fmt.Sprint(len(s.queue)) + "줄도 실행하지 않았습니다\x1b[0m\r\n")
			s.queue = nil
		}
		pend := s.pending
		if s.pastedTail {
			pend = ""
		}
		s.pending, s.pastedTail = "", false
		s.redrawPrompt()
		if pend != "" {
			s.buf.set(pend)
			s.render()
		}
		return
	case kCtrl:
		if k.r == 'c' || k.r == 'g' {
			b.reset()
			s.confirmKey(key{kind: kEnter})
			return
		}
		if k.r == 'u' {
			b.killToStart()
		}
	case kEsc:
		b.reset()
		s.confirmKey(key{kind: kEnter})
		return
	}
	s.render()
}

// ---------------- Ctrl+R 퍼지 검색 ----------------

// histArchivePaths 는 Ctrl+R 이 함께 찾는 기록 파일들이다:
// gosh 기록 파일 전체(같은 폴더의 서버별 history.* 포함)와 tcsh 기록 파일($histfile 또는 ~/.history).
func (s *Session) histArchivePaths() []string {
	var ps []string
	if s.cfg.HistPath != "" {
		dir := filepath.Dir(s.cfg.HistPath)
		base := filepath.Base(s.cfg.HistPath)
		if i := strings.IndexByte(base, '.'); i > 0 {
			base = base[:i]
		}
		if m, _ := filepath.Glob(filepath.Join(dir, base+".*")); len(m) > 0 {
			for _, f := range m {
				if f != s.cfg.HistPath && !strings.Contains(filepath.Base(f), ".tmp") {
					ps = append(ps, f)
				}
			}
		}
		if f := filepath.Join(dir, base); f != s.cfg.HistPath {
			ps = append(ps, f)
		}
		ps = append(ps, s.cfg.HistPath)
	}
	// 다른 계정이 쓴 기록은 섞지 않는다
	mine := ps[:0]
	for _, p := range ps {
		if ownedByMe(p) {
			mine = append(mine, p)
		}
	}
	ps = mine
	hf := s.cshHistFile
	if hf == "" {
		if h, err := os.UserHomeDir(); err == nil {
			hf = filepath.Join(h, ".history")
		}
	}
	return append([]string{hf}, ps...)
}

func (s *Session) startSearch() {
	s.openSearch(s.buf.String(), s.buf.String(), "")
}

// openRequestedSearch 는 ghist 가 남긴 요청이 있으면 빈 입력줄 위에 검색 화면을 연다.
// line 은 방금 친 ghist 줄: 기록에는 남지만 이번 검색 결과에서는 뺀다.
func (s *Session) openRequestedSearch(line string) {
	q := s.searchReq
	s.searchReq = nil
	if q == nil || s.mode != mPrompt {
		return
	}
	s.openSearch("", *q, line)
}

func (s *Session) openSearch(saved, query, skip string) {
	s.hist.LoadArchive(s.histArchivePaths())
	s.ui = uiSearch
	s.needStatus = true
	s.search = searchState{saved: saved, skip: skip}
	s.search.query.set(query)
	s.updateSearch()
	s.render()
}

func (s *Session) updateSearch() {
	q := s.search.query.String()
	s.search.results = s.hist.Fuzzy(q, 200)
	if s.search.skip != "" {
		kept := s.search.results[:0]
		for _, m := range s.search.results {
			if strings.TrimSpace(m.Text) != s.search.skip {
				kept = append(kept, m)
			}
		}
		s.search.results = kept
	}
	if s.search.sel >= len(s.search.results) {
		s.search.sel = 0
	}
}

func (s *Session) endSearch(accept bool) {
	if s.ham.Composing() {
		s.search.query.insert(s.ham.Flush())
	}
	if accept && len(s.search.results) > 0 {
		s.buf.set(s.search.results[s.search.sel].Text)
	} else {
		s.buf.set(s.search.saved)
	}
	s.ui = uiNormal
	s.needStatus = true
	s.render()
}

func (s *Session) searchKey(k key) {
	q := &s.search.query
	if s.kr && k.kind == kRune && k.r < 0x80 {
		if c, ok := s.ham.Feed(k.r); ok {
			q.insert(c)
			s.search.sel = 0
			s.updateSearch()
			s.render()
			return
		}
	}
	if k.kind == kBackspace && s.ham.Composing() {
		s.ham.Backspace()
		s.render()
		return
	}
	if s.ham.Composing() {
		q.insert(s.ham.Flush())
	}
	switch k.kind {
	case kRune:
		q.insert(string(k.r))
		s.search.sel = 0
		s.updateSearch()
	case kPaste:
		q.insert(strings.ReplaceAll(k.text, "\n", " "))
		s.updateSearch()
	case kBackspace:
		q.backspace()
		s.search.sel = 0
		s.updateSearch()
	case kUp:
		s.moveSel(1)
	case kDown:
		s.moveSel(-1)
	case kEnter, kTab, kRight:
		s.endSearch(true)
		return
	case kEsc:
		s.endSearch(false)
		return
	case kCtrl:
		switch k.r {
		case 'r', 'p':
			s.moveSel(1)
		case 's', 'n':
			s.moveSel(-1)
		case 'c', 'g':
			s.endSearch(false)
			return
		case 'u':
			q.killToStart()
			s.updateSearch()
		case 'w':
			q.killWordBack()
			s.updateSearch()
		case 'j', 'm':
			s.endSearch(true)
			return
		}
	}
	s.render()
}

// moveSel 은 검색 결과 선택을 옮긴다. +1 = 더 아래(오래된 쪽)
func (s *Session) moveSel(d int) {
	n := len(s.search.results)
	if n == 0 {
		return
	}
	s.search.sel = (s.search.sel + d + n) % n
}

// ---------------- 그리기 ----------------

type cell struct {
	r     rune
	style string
}

type pos struct{ row, col int }

func advance(p pos, w, cols int) pos {
	if w <= 0 {
		return p
	}
	if p.col+w > cols {
		p.row++
		p.col = 0
	}
	p.col += w
	return p
}

func norm(p pos, cols int) pos {
	if p.col >= cols {
		return pos{p.row + 1, 0}
	}
	return p
}

// promptLastLine 은 프롬프트의 마지막 줄(원본 바이트)을 돌려준다.
func promptLastLine(p []byte) string {
	s := string(p)
	if i := strings.LastIndexAny(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.LastIndex(s, "\r"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// 크기를 바꾸는 동안(settle 전)에는 이미 그린 줄을 건드리지 않는다. 잠시 뒤 settle 이 지금 내용으로 다시 그린다.
func (s *Session) render() {
	if s.mode == mPrompt && s.drawn && !s.settleAt.IsZero() {
		return
	}
	s.renderWith(true)
}

// renderWith 는 프롬프트 마지막 줄 + 입력 내용을 다시 그린다. extras=false 면 고스트·안내·검색창 없이.
func (s *Session) renderWith(extras bool) {
	if s.mode != mPrompt {
		return
	}
	cols := s.cols
	if cols < 2 {
		cols = 80
	}
	var plast string
	var cells []cell
	cursorIdx := 0
	var panel []string
	hinted := false // panel 이 도구 안내인지 (화면이 낮으면 줄인다)

	switch s.ui {
	case uiPaste:
		plast = "\x1b[1;33m" + pastePrompt + "\x1b[0m"
		s.ghost = ""
	case uiConfirm:
		plast = "\x1b[1;33m" + confirmPrompt + "\x1b[0m"
		for _, r := range s.confirm.buf.r[:s.confirm.buf.cur] {
			cells = append(cells, cell{r, ""})
		}
		if s.ham.Composing() {
			for _, r := range s.ham.Preedit() {
				cells = append(cells, cell{r, "\x1b[4m"})
			}
		}
		cursorIdx = len(cells)
		for _, r := range s.confirm.buf.r[s.confirm.buf.cur:] {
			cells = append(cells, cell{r, ""})
		}
		s.ghost = ""
	default:
		plast = promptLastLine(s.prompt)
		line := s.buf.String()
		if s.ui == uiSearch {
			if len(s.search.results) > 0 {
				line = s.search.results[s.search.sel].Text
			} else {
				line = s.search.saved
			}
		}
		styles := s.lineStyles(line)
		rs := []rune(line)
		cur := s.buf.cur
		if s.ui == uiSearch {
			cur = len(rs)
		}
		for i, r := range rs[:cur] {
			cells = append(cells, cell{r, styles[i]})
		}
		if s.ui == uiNormal && s.ham.Composing() {
			for _, r := range s.ham.Preedit() {
				cells = append(cells, cell{r, "\x1b[4m"})
			}
		}
		cursorIdx = len(cells)
		for i, r := range rs[cur:] {
			cells = append(cells, cell{r, styles[cur+i]})
		}
		s.ghost = ""
		if extras && s.ui == uiNormal && !s.noGhost {
			if s.buf.atEnd() && !s.buf.empty() && !s.ham.Composing() {
				if sug := s.hist.Suggest(line); sug != "" {
					s.ghost = sug[len(line):]
				}
			}
			if s.ghost != "" {
				for _, r := range s.ghost {
					cells = append(cells, cell{r, "\x1b[90m"})
				}
			} else if s.buf.empty() && s.hlf.Active() && !s.ham.Composing() {
				for _, r := range hlHint {
					cells = append(cells, cell{r, "\x1b[2;37m"})
				}
			}
			// 도구 안내·"→ 완성": 그리기만 한다. s.ghost 에 넣지 않는다 (→ 가 그대로 입력하므로)
			if s.buf.atEnd() && !s.buf.empty() && !s.ham.Composing() {
				th, words, spaced, known := s.anyHint(line)
				tail, style := "", "\x1b[90m"
				if known {
					tail = th.inline(words, spaced)
				}
				if s.ghost != "" {
					tail, style = hintAccept, "\x1b[2;90m"
				}
				if tail != "" && fitsRow(plast, cells, tail, cols) {
					for _, r := range tail {
						cells = append(cells, cell{r, style})
					}
				}
				if known {
					panel = th.lines(words, spaced, cols)
				}
				hinted = true
			}
		}
		if extras && s.ui == uiSearch {
			panel = s.searchPanel(cols)
		}
	}

	// 위치 계산
	p := pos{}
	for _, r := range []rune(width.StripANSI(plast)) {
		p = advance(p, width.Rune(r), cols)
	}
	next := layout{cols: s.cols}
	for _, r := range []rune(width.StripANSI(plast)) {
		next.w = append(next.w, uint8(width.Rune(r)))
	}
	next.cur = len(next.w)
	c := p
	e := p
	for i, ce := range cells {
		w := width.Rune(ce.r)
		next.w = append(next.w, uint8(w))
		if i < cursorIdx {
			c = advance(c, w, cols)
			next.cur++
		}
		e = advance(e, w, cols)
	}
	// 고스트·안내가 화면 줄을 넘치면 잘라낸다 (커서 뒤 장식만)
	curP := norm(c, cols)
	endP := norm(e, cols)
	next.nl = e.col >= cols && cursorIdx == len(cells)
	if hinted {
		// 입력과 안내가 화면(상태창 제외)보다 길어지면 커서를 되돌리지 못하므로 안내를 줄인다
		room := s.childRows() - endP.row - 1
		if room < 0 {
			room = 0
		}
		if len(panel) > room {
			panel = panel[:room]
		}
	}

	if s.drawn && s.lay.cols != s.cols {
		s.curRow = s.promptUp() // 폭이 바뀐 뒤 아직 다시 맞추지 않음 (settle 전에 키를 침)
	}
	s.lay = next
	o := &s.out
	o.WriteString("\x1b[?25l")
	if s.drawn && s.curRow > 0 {
		fmt.Fprintf(o, "\x1b[%dA", s.curRow)
	}
	o.WriteString("\r")
	o.WriteString(plast)
	o.WriteString("\x1b[0m")
	style := ""
	for _, ce := range cells {
		if ce.style != style {
			o.WriteString("\x1b[0m")
			o.WriteString(ce.style)
			style = ce.style
		}
		o.WriteRune(ce.r)
	}
	o.WriteString("\x1b[0m")
	if e.col >= cols {
		o.WriteString("\r\n")
	}
	o.WriteString("\x1b[K")
	at := endP.row
	// 이전에 더 많이 쓴 줄 지우기
	oldBottom := 0
	if s.drawn {
		oldBottom = s.endRow + s.panelRows
	}
	for _, pl := range panel {
		o.WriteString("\r\n")
		o.WriteString(pl)
		o.WriteString("\x1b[0m\x1b[K")
		at++
	}
	for at < oldBottom {
		o.WriteString("\x1b[B\r\x1b[K")
		at++
	}
	if at > curP.row {
		fmt.Fprintf(o, "\x1b[%dA", at-curP.row)
	}
	o.WriteString("\r")
	if curP.col > 0 {
		fmt.Fprintf(o, "\x1b[%dC", curP.col)
	}
	o.WriteString("\x1b[?25h")
	s.drawn = true
	s.curRow = curP.row
	s.endRow = endP.row
	s.endCol = endP.col
	s.panelRows = len(panel)
}

// fitsRow 는 tail 을 붙여도 마지막 줄을 넘기지 않는지 본다.
func fitsRow(plast string, cells []cell, tail string, cols int) bool {
	p := pos{}
	for _, r := range width.StripANSI(plast) {
		p = advance(p, width.Rune(r), cols)
	}
	for _, c := range cells {
		p = advance(p, width.Rune(c.r), cols)
	}
	row := p.row
	for _, r := range tail {
		p = advance(p, width.Rune(r), cols)
	}
	return p.row == row && p.col < cols
}

// moveToEnd 는 커서를 입력 끝으로 옮긴다 (패널은 지운다).
func (s *Session) moveToEnd() {
	if !s.drawn {
		return
	}
	if s.endRow > s.curRow {
		fmt.Fprintf(&s.out, "\x1b[%dB", s.endRow-s.curRow)
	}
	s.curRow = s.endRow
	// 끝 열로
	s.out.WriteString("\r")
	plast := promptLastLine(s.prompt)
	if s.ui == uiConfirm {
		plast = confirmPrompt
	}
	if s.ui == uiPaste {
		plast = pastePrompt
	}
	p := pos{}
	for _, r := range []rune(width.StripANSI(plast)) {
		p = advance(p, width.Rune(r), s.cols)
	}
	src := s.buf.r
	if s.ui == uiConfirm {
		src = s.confirm.buf.r
	}
	if s.ui == uiPaste {
		src = nil
	}
	for _, r := range src {
		p = advance(p, width.Rune(r), s.cols)
	}
	p = norm(p, s.cols)
	if p.col > 0 {
		fmt.Fprintf(&s.out, "\x1b[%dC", p.col)
	}
}

// finishLine 은 고스트·검색창 없이 마지막으로 그리고 커서를 다음 줄 첫 칸으로 옮긴다.
func (s *Session) finishLine() {
	if s.ham.Composing() {
		s.buf.insert(s.ham.Flush())
	}
	ui := s.ui
	if ui == uiSearch {
		s.ui = uiNormal
		s.needStatus = true
	}
	s.renderWith(false)
	s.moveToEnd()
	s.newlineAfterEnd()
	s.drawn = false
	s.curRow, s.endRow, s.panelRows = 0, 0, 0
	_ = ui
}

// clearEditor 는 비동기 출력이 오기 전에 입력 줄을 정리한다 (내용은 남기고 다음 줄로).
func (s *Session) clearEditor() {
	if !s.drawn {
		return
	}
	s.renderWith(false)
	s.moveToEnd()
	s.newlineAfterEnd()
	s.drawn = false
}

// newlineAfterEnd 는 입력이 화면 폭에 딱 맞아 이미 다음 줄 첫 칸이면 줄바꿈을 생략한다.
func (s *Session) newlineAfterEnd() {
	if s.endCol == 0 && s.endRow > 0 {
		return
	}
	s.out.WriteString("\r\n")
}

// lineStyles 는 입력 줄의 글자별 색을 정한다: 첫 단어(명령)는 초록, hl 단어는 강조색.
func (s *Session) lineStyles(line string) []string {
	rs := []rune(line)
	st := make([]string, len(rs))
	// 각 명령의 첫 단어
	start := true
	i := 0
	for i < len(rs) {
		r := rs[i]
		if isSpaceRune(r) {
			i++
			continue
		}
		if isCmdSepAt(rs, i) {
			st[i] = "\x1b[36m"
			start = true
			i++
			continue
		}
		if r == ')' {
			i++
			continue
		}
		j := i
		for j < len(rs) && !isSpaceRune(rs[j]) && !isCmdSepAt(rs, j) && rs[j] != ')' {
			j++
		}
		if start {
			w := string(rs[i:j])
			color := ""
			// 경로가 든 단어는 색을 칠하지 않는다: 키 입력마다 파일을 stat 하면 NFS 요청이 생긴다
			if strings.ContainsRune(w, '/') || strings.HasPrefix(w, "$") || strings.ContainsAny(w, "\"'") {
				color = ""
			} else if bashWords[w] {
				color = "\x1b[1;36m" // bash 문법 (브리지가 처리)
			} else if s.isKnownCommand(w) {
				color = "\x1b[1;32m"
			} else if !strings.Contains(w, "=") && !strings.HasPrefix(w, ":") {
				color = "\x1b[31m"
			}
			for k := i; k < j; k++ {
				st[k] = color
			}
			// for/if/while 뒤 단어·do/then 뒤 단어도 명령 위치
			start = w == "do" || w == "then" || w == "else" || w == "time" || w == "sudo" || w == "nohup" || w == "env"
		}
		i = j
	}
	// hl 강조 (바이트 → 룬 위치)
	if s.hlf.Active() {
		for _, rg := range s.hlf.Ranges(line) {
			a := utf8.RuneCountInString(line[:rg.Start])
			b := utf8.RuneCountInString(line[:rg.End])
			for m := a; m < b && m < len(st); m++ {
				st[m] = rg.Color
			}
		}
	}
	return st
}

// bashWords 는 bash 문법 단어 (bash 브리지가 변환·위임하므로 '없는 명령' 빨강으로 칠하지 않는다)
var bashWords = map[string]bool{"export": true, "unset": true, "for": true, "do": true, "done": true, "while": true,
	"until": true, "then": true, "fi": true, "elif": true, "case": true, "esac": true, "function": true, "local": true,
	"declare": true, "select": true, "in": true, "[[": true, "((": true, ":b": true, ":c": true}

// isCmdSepAt 은 rs[i] 가 명령 구분자인지 본다. 2>&1, >&, <& 의 & 는 리다이렉션이라 구분자가 아니다.
func isCmdSepAt(rs []rune, i int) bool {
	r := rs[i]
	switch r {
	case ';', '|', '(', '`':
		return true
	case '&':
		if i > 0 && (rs[i-1] == '>' || rs[i-1] == '<') {
			return false
		}
		if i+1 < len(rs) && rs[i+1] == '>' {
			return false
		}
		return true
	}
	return false
}

func (s *Session) searchPanel(cols int) []string {
	max := 8
	if s.rows-4 < max {
		max = s.rows - 4
	}
	if max < 1 {
		max = 1
	}
	q := s.search.query.String()
	pre := ""
	if s.ham.Composing() {
		pre = "\x1b[4m" + s.ham.Preedit() + "\x1b[0m"
	}
	n := len(s.search.results)
	head := fmt.Sprintf("\x1b[1;36m기록 검색›\x1b[0m %s%s\x1b[7m \x1b[0m", q, pre)
	keys := fmt.Sprintf("%d건 · ↑↓ 선택 · Enter 넣기 · ESC 취소", n)
	if q == "" && pre == "" {
		// 빈 칸 안내: 그리기만 하고 검색어에는 들어가지 않는다. 좁으면 키 설명을 줄인다(상태줄에도 있다).
		head += "\x1b[90m찾을 낱말을 입력 (비워 두면 최근 명령부터)\x1b[0m"
		if width.String(width.StripANSI(head))+2+width.String(keys) > cols-1 {
			keys = fmt.Sprintf("%d건 · ESC 취소", n)
		}
	}
	head += "  \x1b[2m" + keys + "\x1b[0m"
	lines := []string{head}
	res := s.search.results
	first := 0
	if s.search.sel >= max {
		first = s.search.sel - max + 1
	}
	for i := first; i < len(res) && i < first+max; i++ {
		m := res[i]
		txt := []rune(m.Text)
		mark := map[int]bool{}
		for _, p := range m.Pos {
			mark[p] = true
		}
		var b strings.Builder
		w := 2
		if i == s.search.sel {
			b.WriteString("\x1b[7m› ")
		} else {
			b.WriteString("  ")
		}
		for k, r := range txt {
			rw := width.Rune(r)
			if w+rw > cols-1 {
				b.WriteString("…")
				break
			}
			if mark[k] {
				b.WriteString("\x1b[1;33m")
				b.WriteRune(r)
				b.WriteString("\x1b[22;39m")
			} else {
				b.WriteRune(r)
			}
			w += rw
		}
		b.WriteString("\x1b[0m")
		lines = append(lines, b.String())
	}
	if len(res) == 0 {
		lines = append(lines, "  \x1b[2m(일치하는 기록 없음)\x1b[0m")
	}
	// 각 줄이 화면 폭을 넘지 않게
	for i, l := range lines {
		if width.String(width.StripANSI(l)) > cols-1 {
			lines[i] = truncANSI(l, cols-1)
		}
	}
	return lines
}

// truncANSI 는 제어열을 살리며 표시 폭 w 로 자른다.
func truncANSI(s string, w int) string {
	var b strings.Builder
	n := 0
	i := 0
	for i < len(s) {
		if s[i] == 0x1b {
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
					j++
				}
				j++
			}
			if j > len(s) {
				j = len(s)
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		rw := width.Rune(r)
		if n+rw > w {
			break
		}
		b.WriteRune(r)
		n += rw
		i += sz
	}
	b.WriteString("\x1b[0m")
	return b.String()
}
