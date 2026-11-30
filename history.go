// history.go - 드라이버 작업 이력(LOG/history.log): 언제 어떤 user 가 어느 서버를 어떤 버전에서 어떤 버전으로 바꿨는지 한 줄씩 남긴다
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// history 는 여러 호스트가 함께 쓰는 이력 파일이다. 파일을 열지 않았으면(f == nil) 아무것도 쓰지 않는다.
type history struct {
	mu   sync.Mutex
	f    *os.File
	user string
	run  []*Target // 드라이버 작업 중인 호스트 (취소하면 이 호스트들을 '취소' 로 남긴다)
}

// hist 는 이번 실행의 이력이다. Ctrl+C 처리(interrupt.go)에서도 쓴다.
var hist history

// open 은 이력 파일을 이어 쓰기로 연다(폴더가 없으면 만든다). path 가 비면 쓰지 않는다.
func (h *history) open(path, user string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	h.mu.Lock()
	h.f, h.user = f, user
	h.mu.Unlock()
	return nil
}

// track 은 work 를 하고 드라이버를 설치하는 호스트면 결과를 한 줄 남긴다.
// DCGM 만 맞추거나 삭제하는 호스트와 건너뛴 호스트는 버전이 바뀌지 않으므로 남기지 않는다.
func (h *history) track(t *Target, work func()) {
	if t.DcgmOnly || t.RemoveOnly {
		work()
		return
	}
	h.mu.Lock()
	h.run = append(h.run, t)
	h.mu.Unlock()
	work()
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, r := range h.run {
		if r == t {
			h.run = append(h.run[:i], h.run[i+1:]...)
			break
		}
	}
	if t.Skip == "" {
		h.write(t, histResult(t))
	}
}

// cancel 은 kill 로 작업을 끊고, 작업 중이던 호스트를 '취소' 로 남긴 뒤 더 쓰지 않는다.
// 잠근 채 끊으므로 끊겨서 실패한 호스트가 '실패' 로 먼저 기록되지 않는다.
func (h *history) cancel(kill func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	kill()
	for _, t := range h.run {
		h.write(t, "취소(대상 서버에서 결과 확인 필요)")
	}
	h.f = nil
}

// write 는 한 줄을 쓴다(h.mu 를 잠근 상태에서 부른다).
func (h *history) write(t *Target, result string) {
	if h.f == nil {
		return
	}
	from := t.Status.Driver
	if from == "" {
		from = "없음/미확인"
	}
	_, err := fmt.Fprintf(h.f, "%s user=%s %s %s -> %s %s\n",
		time.Now().Format("2006-01-02 15:04:05"), h.user, t.Host, from, t.Version, result)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[%s] 이력을 쓰지 못했습니다: %v\n", t.Host, err)
	}
}

// histResult 는 드라이버 기준 결과다. 요청 버전이 설치됐으면 뒤 단계(DCGM·rc.local)가 실패해도 성공이고 사유만 붙인다.
func histResult(t *Target) string {
	switch {
	case t.Fail == "":
		return "성공"
	case t.NewDriver == t.Version:
		return "성공(이후 단계 실패: " + t.Fail + ")"
	default:
		return "실패(" + t.Fail + ")"
	}
}
