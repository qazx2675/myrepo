// interrupt.go - Ctrl+C 를 3초 안에 두 번 눌러야 취소한다. gossh·goscp 는 첫 Ctrl+C 에 끊기지 않게 분리해 실행한다.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const cancelWindow = 3 * time.Second

// ctrlC 는 마지막으로 Ctrl+C 를 누른 시각이다.
type ctrlC struct{ last time.Time }

// press 는 직전 Ctrl+C 로부터 3초 안에 다시 눌렀으면 true 를 돌려준다.
func (c *ctrlC) press(now time.Time) bool {
	again := !c.last.IsZero() && now.Sub(c.last) <= cancelWindow
	c.last = now
	return again
}

// procs 는 실행 중인 gossh·goscp 다. canceled 가 되면 새로 실행하지 않는다.
var procs = struct {
	sync.Mutex
	run      map[*exec.Cmd]bool
	canceled bool
}{run: map[*exec.Cmd]bool{}}

// runChild 는 c 를 별도 프로세스 그룹에서 실행하고 끝날 때까지 기다린다.
func runChild(c *exec.Cmd) error {
	detach(c)
	procs.Lock()
	if procs.canceled {
		procs.Unlock()
		return errors.New("취소됨")
	}
	if err := c.Start(); err != nil {
		procs.Unlock()
		return err
	}
	procs.run[c] = true
	procs.Unlock()
	err := c.Wait()
	procs.Lock()
	delete(procs.run, c)
	procs.Unlock()
	return err
}

// cancelAll 은 실행 중인 gossh·goscp 를 모두 끝내고 더 실행하지 못하게 한다.
func cancelAll() {
	procs.Lock()
	defer procs.Unlock()
	procs.canceled = true
	for c := range procs.run {
		killGroup(c)
	}
}

// watchInterrupt 는 신호를 기다린다. Ctrl+C 는 3초 안에 두 번이면 취소하고(종료코드 130),
// SIGTERM·SIGHUP(세션 끊김)은 바로 취소한다.
func watchInterrupt() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		var cc ctrlC
		for s := range ch {
			if s == os.Interrupt && !cc.press(time.Now()) {
				fmt.Fprintln(os.Stderr, "\n취소하려면 3초 안에 Ctrl+C 를 한 번 더 누르세요. (작업은 계속 진행 중입니다)")
				continue
			}
			hist.cancel(cancelAll)
			fmt.Fprintln(os.Stderr, "\n취소했습니다. 이미 시작한 설치는 대상 서버에서 계속될 수 있으니 확인하세요. (fail_list 는 새로 쓰지 않았습니다)")
			os.Exit(130)
		}
	}()
}
