package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// account_prompt.go 는 계정 추가 흐름(offerAccountCreateP)의 질문·입력·진행 표시를 한곳으로 모은 인터페이스입니다.
// 같은 흐름을 터미널(termPrompter)과 TUI(tuiPrompter, account_prompt_tui.go)에서 쓰기 위함입니다.
// 질문 문구는 두 구현이 같고, 터미널 구현은 예전 출력·입력 규칙(-stdin-ok, 터미널 아님이면 묻지 않음, 붙여넣기 거부)을 그대로 지킵니다.

// maxRoleTry 는 번호 질문(권한 등)을 다시 묻는 최대 횟수입니다.
const maxRoleTry = 5

type acctPrompter interface {
	Out() io.Writer                                   // 목록·진행 문구 (TUI: 텍스트 화면 버퍼)
	Confirm(q string, defaultYes bool) (bool, error)  // [Y/n] / [y/N] — q 에는 "[Y/n]" 을 넣지 않는다
	Choose(title string, items []string) (int, error) // 권한 선택
	Line(prompt string) (string, error)               // 관리자 ID — 입력이 끝났으면(줄 끝 없이 EOF) io.EOF 와 함께 읽은 글자를 돌려줌
	Secret(prompt string) (string, error)             // 관리자 비밀번호 (화면 표시 안 함)
	Progress(title string, fn func())                 // TUI: ui.Progress, 터미널: 그냥 실행
}

// errPromptAbort 는 TUI 에서 Ctrl+X/Esc 로 입력·선택을 취소했을 때의 오류입니다.
var errPromptAbort = errors.New("입력이 취소되었습니다")

// 선택 구현 (없으면 터미널과 같이 동작하는 기본값):
//   - acctInteractive: 질문을 받을 수 있는가 (터미널 구현: -stdin-ok 이거나 표준입력이 터미널, TUI 는 항상)
//   - acctSecretInput: 비밀번호를 입력받을 수 있는가 (터미널 구현: 표준입력이 터미널일 때만)
//   - acctFlusher:     앞에서 눌러 둔 키를 비움 (터미널 구현만 — 점검 중 친 Enter 가 답으로 읽히지 않게)
//   - acctOutFlusher:  Out 에 쌓은 글을 화면에 반영 (TUI 만)
//   - acctMenuChooser: 권한을 번호 입력 줄이 아니라 Choose 목록으로 고르는 구현 (TUI 만)
type (
	acctInteractive interface{ interactive() bool }
	acctSecretInput interface{ secretOK() bool }
	acctFlusher     interface{ flushInput() }
	acctOutFlusher  interface{ flushOut() }
	acctMenuChooser interface{ menuChoose() bool }
)

func prInteractive(pr acctPrompter) bool {
	if i, ok := pr.(acctInteractive); ok {
		return i.interactive()
	}
	return true
}

// prSecretOK 는 비밀번호(Secret)를 입력받을 수 있는지입니다. 비밀번호는 터미널에서만 받으므로 -stdin-ok 파이프에서는 false.
func prSecretOK(pr acctPrompter) bool {
	if s, ok := pr.(acctSecretInput); ok {
		return s.secretOK()
	}
	return true
}

func prFlushInput(pr acctPrompter) {
	if f, ok := pr.(acctFlusher); ok {
		f.flushInput()
	}
}

func prFlushOut(pr acctPrompter) {
	if f, ok := pr.(acctOutFlusher); ok {
		f.flushOut()
	}
}

func prMenu(pr acctPrompter) bool {
	m, ok := pr.(acctMenuChooser)
	return ok && m.menuChoose()
}

// termPrompter 는 터미널(표준입력 in, 화면 w)로 묻는 구현입니다. 입력은 줄 단위로 바이트씩 읽습니다 (뒤이은 질문의 입력을 삼키지 않음).
type termPrompter struct {
	in      *os.File
	w       io.Writer
	stdinOK bool
}

func newTermPrompter(in *os.File, w io.Writer, stdinOK bool) acctPrompter {
	return &termPrompter{in: in, w: w, stdinOK: stdinOK}
}

func (p *termPrompter) Out() io.Writer { return p.w }

// interactive 는 터미널이 아니면 -stdin-ok 없이는 묻지 않는 규칙입니다.
func (p *termPrompter) interactive() bool { return p.stdinOK || stdinIsTerminal(p.in) }

func (p *termPrompter) secretOK() bool { return stdinIsTerminal(p.in) }

func (p *termPrompter) flushInput() {
	if stdinIsTerminal(p.in) {
		ttyFlushInput(int(p.in.Fd()))
	}
}

// Confirm 은 한 줄을 읽어 y/n 을 판정합니다 (askYesNo 와 같음: defaultYes 면 빈 입력도 y, EOF 는 n). 줄 끝 없이 빈 입력으로 끝났으면 io.EOF 도 돌려줍니다.
func (p *termPrompter) Confirm(q string, defaultYes bool) (bool, error) {
	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	fmt.Fprint(p.w, q+suffix)
	line := readRawLine(p.in)
	eof := !strings.HasSuffix(line, "\n")
	if eof {
		fmt.Fprintln(p.w)
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true, nil
	case "":
		if eof {
			return false, io.EOF
		}
		return defaultYes, nil
	}
	return false, nil
}

// Choose 는 번호 목록을 보여 주고 번호를 받습니다 (최대 maxRoleTry 번 다시 묻고, 입력이 끝나면 오류). 번호 목록 문구는 권한 질문과 같은 모양입니다.
func (p *termPrompter) Choose(title string, items []string) (int, error) {
	if len(items) == 0 {
		return -1, errors.New("고를 항목이 없습니다")
	}
	fmt.Fprintln(p.w, title)
	for i, it := range items {
		fmt.Fprintf(p.w, "  %d %s\n", i+1, it)
	}
	for try := 0; try < maxRoleTry; try++ {
		text, err := p.Line(fmt.Sprintf("선택 [1-%d]: ", len(items)))
		if err != nil && !(errors.Is(err, io.EOF) && text != "") {
			return -1, err
		}
		if n, serr := strconv.Atoi(text); serr == nil && n >= 1 && n <= len(items) {
			return n - 1, nil
		}
		fmt.Fprintf(p.w, "1~%d 중에서 고르십시오.\n", len(items))
	}
	return -1, errors.New("선택이 올바르지 않아 중단합니다")
}

// Line 은 한 줄을 읽어 앞뒤 공백을 지웁니다. 줄 끝 없이 입력이 끝났으면 줄바꿈을 한 번 쓰고 io.EOF 와 읽은 글자를 돌려줍니다.
func (p *termPrompter) Line(prompt string) (string, error) {
	fmt.Fprint(p.w, prompt)
	line := readRawLine(p.in)
	text := strings.TrimSpace(line)
	if !strings.HasSuffix(line, "\n") {
		fmt.Fprintln(p.w)
		return text, io.EOF
	}
	return text, nil
}

// Secret 은 비밀번호를 터미널에서 직접 입력받습니다 (* 표시, 붙여넣기 거부 — readAdminPassword).
func (p *termPrompter) Secret(prompt string) (string, error) {
	return readAdminPassword(p.in, p.w, prompt)
}

func (p *termPrompter) Progress(title string, fn func()) { fn() }

// readRawLine 은 한 줄만 바이트 단위로 읽습니다 (버퍼링하면 뒤이은 질문의 입력을 삼킬 수 있음, 256바이트까지). 줄 끝 \n 포함.
func readRawLine(in io.Reader) string {
	var sb strings.Builder
	one := make([]byte, 1)
	for sb.Len() < 256 {
		n, err := in.Read(one)
		if n == 1 {
			sb.WriteByte(one[0])
			if one[0] == '\n' {
				break
			}
		}
		if err != nil {
			break
		}
	}
	return sb.String()
}
