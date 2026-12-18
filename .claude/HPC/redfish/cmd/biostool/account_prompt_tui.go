package main

import (
	"io"
	"strings"
	"sync"
)

// account_prompt_tui.go 는 acctPrompter 의 TUI 구현입니다. 질문은 TUI 의 Ask·Choose·InputLine·InputSecret 으로 하고,
// Out 에 쓴 글(목록·진행 문구)은 버퍼에 쌓았다가 질문 직전·진행 중·끝에 글 보기("계정 추가")로 화면에 올립니다.
// 화면 갱신은 질문을 하는 쪽(주 goroutine)에서만 합니다 — Progress 안의 goroutine 이 쓴 글은 버퍼에만 쌓입니다.

const tuiAcctTitle = "계정 추가"

type tuiPrompter struct {
	ui *TUI

	mu    sync.Mutex
	lines []string // 끝난 줄
	part  []byte   // 아직 줄바꿈이 없는 끝부분
}

func newTUIPrompter(ui *TUI) acctPrompter { return &tuiPrompter{ui: ui} }

// Write 는 Out 으로 쓴 글을 줄 단위로 쌓습니다 (색 코드는 지움).
func (p *tuiPrompter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.part = append(p.part, b...)
	for {
		i := strings.IndexByte(string(p.part), '\n')
		if i < 0 {
			break
		}
		p.lines = append(p.lines, tuiStripANSI(strings.TrimRight(string(p.part[:i]), "\r")))
		p.part = p.part[i+1:]
	}
	return len(b), nil
}

func (p *tuiPrompter) Out() io.Writer { return p }

// flushOut 은 쌓인 글을 글 보기로 올리고 맨 아래로 스크롤합니다.
func (p *tuiPrompter) flushOut() {
	p.mu.Lock()
	ls := append([]string(nil), p.lines...)
	if len(p.part) > 0 {
		ls = append(ls, tuiStripANSI(string(p.part)))
	}
	p.mu.Unlock()
	p.ui.SetText(tuiAcctTitle, ls)
	p.ui.top = len(ls)
	p.ui.clampTop()
}

func (p *tuiPrompter) menuChoose() bool { return true }

// promptTitle 은 터미널용 질문 문구를 TUI 입력 상자 제목으로 바꿉니다 (앞뒤 줄바꿈·끝의 ":" 를 뺌 — 상자가 ": " 를 붙임).
func promptTitle(s string) string {
	return strings.TrimSuffix(strings.TrimSpace(s), ":")
}

// Confirm 은 TUI 의 y/n 질문입니다 (기본값 표시 없음 — 키를 눌러야 함). 취소(Ctrl+X/Esc)·입력 끝은 n 입니다.
func (p *tuiPrompter) Confirm(q string, defaultYes bool) (bool, error) {
	p.flushOut()
	return p.ui.Ask(strings.TrimSpace(q)) == TUIYes, nil
}

func (p *tuiPrompter) Choose(title string, items []string) (int, error) {
	p.flushOut()
	i, ok := p.ui.Choose(title, items)
	if !ok {
		return -1, errPromptAbort
	}
	return i, nil
}

func (p *tuiPrompter) Line(prompt string) (string, error) {
	p.flushOut()
	s, ok := p.ui.InputLine(promptTitle(prompt), "")
	if !ok {
		return "", errPromptAbort
	}
	return s, nil
}

func (p *tuiPrompter) Secret(prompt string) (string, error) {
	p.flushOut()
	s, ok := p.ui.InputSecret(promptTitle(prompt))
	if !ok {
		return "", errPromptAbort
	}
	return s, nil
}

// Progress 는 fn 을 TUI 진행 줄과 함께 돌립니다 (Ctrl+X 로 취소 요청이 와도 fn 은 끝까지 돕니다 — 쓰기 중간에 멈추지 않음).
func (p *tuiPrompter) Progress(title string, fn func()) {
	p.flushOut()
	_ = p.ui.Progress(title, func(j *TUIJob) error {
		fn()
		return nil
	})
}
