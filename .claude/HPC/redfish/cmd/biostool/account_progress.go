package main

// account_progress.go — account create 의 진행 줄 (점검 [1/2] · 생성 [2/2]).
// progress.go 의 제자리 갱신(200ms 마다 한 번, 워커 수와 무관)을 쓰고 막대·백분율·성공/실패 수만 더합니다.
// 표준출력이 터미널일 때만 그립니다 — 파이프·파일로 보내면 아무것도 쓰지 않습니다.

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	acctTagOK   = "ok"
	acctTagFail = "fail"
	acctTagSkip = "skip"
	acctBarMax  = 30 // 막대 최대 칸 수
	acctBarMin  = 8  // 이보다 좁으면 막대를 뺀다
)

// acctProgress 는 진행 줄입니다. nil 이면 모든 메서드가 아무 일도 하지 않습니다.
type acctProgress struct {
	p               *progress
	okText, badText string
}

// newAcctProgress 는 표준출력이 터미널이면 진행 줄을, 아니면 nil 을 돌려줍니다.
func newAcctProgress() *acctProgress {
	fd := int(os.Stdout.Fd())
	if os.Getenv("TERM") == "dumb" || !ttyIsTerminal(fd) {
		return nil
	}
	return newAcctProgressTo(os.Stdout, func() int { w, _ := tuiTermSize(fd); return w })
}

func newAcctProgressTo(w io.Writer, width func() int) *acctProgress {
	a := &acctProgress{p: newProgress(w, true, 2)}
	a.p.width, a.p.render = width, a.line
	return a
}

// start 는 idx 번째 단계를 시작합니다. okText·badText 는 성공·실패 수 앞의 말입니다.
func (a *acctProgress) start(idx int, name string, total int, okText, badText string) {
	if a == nil {
		return
	}
	a.p.mu.Lock()
	a.okText, a.badText = okText, badText
	a.p.mu.Unlock()
	a.p.Stage(idx, name, total)
	a.p.Start()
}

func (a *acctProgress) add(tag string) {
	if a != nil {
		a.p.Add(tag)
	}
}

// stop 은 마지막 상태를 남기고 줄을 바꿉니다.
func (a *acctProgress) stop() {
	if a != nil {
		a.p.Stop()
	}
}

// line 은 "[1/2 점검] [#####-----] 1600/3200 50% | 접속 1590 안 됨 10 | 01:23" 입니다 (p.mu 를 쥔 채 부름).
// 칸 폭이 터미널마다 다른 문자(블록·가운뎃점)는 쓰지 않습니다.
func (a *acctProgress) line(p *progress, width int) string {
	pct := 100
	if p.total > 0 {
		pct = p.done * 100 / p.total
	}
	el := int(p.now().Sub(p.begin) / time.Second)
	head := fmt.Sprintf("[%d/%d %s] ", p.idx, p.stages, p.name)
	tail := fmt.Sprintf("%d/%d %d%% | %s %d %s %d", p.done, p.total, pct, a.okText, p.counts[acctTagOK], a.badText, p.counts[acctTagFail])
	if n := p.counts[acctTagSkip]; n > 0 {
		tail += fmt.Sprintf(" 건너뜀 %d", n)
	}
	tail += fmt.Sprintf(" | %02d:%02d", el/60, el%60)
	n := width - tuiStrWidth(head) - tuiStrWidth(tail) - 3 // 막대의 [ ] 와 빈칸
	if n > acctBarMax {
		n = acctBarMax
	}
	if n < acctBarMin {
		return head + tail
	}
	fill := n * pct / 100
	return head + "[" + strings.Repeat("#", fill) + strings.Repeat("-", n-fill) + "] " + tail
}

// probeTag 는 점검을 마친 서버를 어느 수에 넣을지입니다 (Source: 관리자든 user1 이든 로그인됨).
func probeTag(h *acctHost) string {
	if h.Source != "" {
		return acctTagOK
	}
	return acctTagFail
}

// applyTag 는 생성·덮어쓰기를 마친 서버를 어느 수에 넣을지입니다 (한 칸이라도 끝내지 못했으면 실패).
func applyTag(hs []*acctHost) string {
	for _, h := range hs {
		switch h.Status {
		case acctCreated, acctWouldCreate, acctExists, acctPrimaryOK, acctPresent, acctPassReset, acctWouldReset, acctRoleUpdated, acctWouldRoleUpdate:
		default:
			return acctTagFail
		}
	}
	return acctTagOK
}
