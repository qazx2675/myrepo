//go:build acctonly

package main

// account_progress.go — account create 의 진행 줄 (점검 [1/2] · 생성 [2/2]).
// progress.go 의 제자리 갱신(200ms 마다 한 번, 워커 수와 무관)을 씁니다.
// 표준출력이 터미널이 아니면 표준에러에 10초마다 한 줄만 냅니다 — 파이프·파일로 받는 결과에는 섞이지 않습니다.

import (
	"io"
	"os"
)

const (
	acctTagOK   = TagOK
	acctTagFail = progTagErr
	acctTagSkip = progTagSkip
)

// acctProgress 는 진행 줄입니다. nil 이면 모든 메서드가 아무 일도 하지 않습니다.
type acctProgress struct {
	p *progress
}

// newAcctProgress 는 표준출력이 터미널이면 그 자리에, 아니면 표준에러에 10초마다 한 줄씩 쓰는 진행 줄입니다 (결과 출력에 섞이지 않음).
func newAcctProgress() *acctProgress {
	fd := int(os.Stdout.Fd())
	if os.Getenv("TERM") == "dumb" || !ttyIsTerminal(fd) {
		return &acctProgress{p: newProgress(os.Stderr, false, 2)}
	}
	return newAcctProgressTo(os.Stdout, func() int { w, _ := tuiTermSize(fd); return w })
}

func newAcctProgressTo(w io.Writer, width func() int) *acctProgress {
	a := &acctProgress{p: newProgress(w, true, 2)}
	a.p.width = width
	return a
}

// newAcctProgressOne 은 단계가 하나인 작업의 진행 줄입니다.
func newAcctProgressOne() *acctProgress {
	a := newAcctProgress()
	a.p.stages = 0
	return a
}

// start 는 idx 번째 단계를 시작합니다. okText·badText 는 성공·실패 수 앞의 말입니다.
func (a *acctProgress) start(idx int, name string, total int, okText, badText string) {
	if a == nil {
		return
	}
	a.p.mu.Lock()
	a.p.okText, a.p.badText = okText, badText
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
