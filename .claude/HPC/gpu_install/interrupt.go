// interrupt.go - Ctrl+C: 3초 안에 두 번이면 5분 넘게 응답 없는 서버만 제외하고, 세 번이면 전체를 취소한다.
// gossh·goscp 는 Ctrl+C 에 바로 끊기지 않게 분리해 실행한다.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const cancelWindow = 3 * time.Second

// slowAfter 넘게 끝나지 않은 원격 작업은 Ctrl+C 두 번으로 제외한다.
const slowAfter = 5 * time.Minute

// excludedFail 은 Ctrl+C 로 제외한 서버의 실패 사유다.
const excludedFail = "excluded by Ctrl+C(check host)"

// ctrlC 는 이어서 누른 Ctrl+C 횟수다.
type ctrlC struct {
	last time.Time
	n    int
}

// press 는 3초 간격 안에서 몇 번째 Ctrl+C 인지 돌려준다.
func (c *ctrlC) press(now time.Time) int {
	if c.last.IsZero() || now.Sub(c.last) > cancelWindow {
		c.n = 0
	}
	c.last = now
	c.n++
	return c.n
}

// child 는 실행 중인 gossh·goscp 하나의 대상 서버("" 면 서버 작업이 아님)와 시작 시각이다.
type child struct {
	host  string
	start time.Time
}

// procs 는 실행 중인 gossh·goscp 다. canceled 가 되면 새로 실행하지 않고, excluded 서버에도 실행하지 않는다.
var procs = struct {
	sync.Mutex
	run      map[*exec.Cmd]child
	excluded map[string]bool
	canceled bool
}{run: map[*exec.Cmd]child{}, excluded: map[string]bool{}}

// runChild 는 c 를 별도 프로세스 그룹에서 실행하고 끝날 때까지 기다린다.
func runChild(c *exec.Cmd) error { return runHostChild(c, "") }

// runHostChild 는 host 서버 작업을 runChild 처럼 실행한다.
func runHostChild(c *exec.Cmd, host string) error {
	detach(c)
	procs.Lock()
	if procs.canceled {
		procs.Unlock()
		return errors.New("취소됨")
	}
	if procs.excluded[host] {
		procs.Unlock()
		return errors.New("Ctrl+C 로 제외한 서버")
	}
	if err := c.Start(); err != nil {
		procs.Unlock()
		return err
	}
	procs.run[c] = child{host, time.Now()}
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

// isExcluded 는 host 를 Ctrl+C 로 제외했는지 본다.
func isExcluded(host string) bool {
	procs.Lock()
	defer procs.Unlock()
	return procs.excluded[host]
}

// runningHosts 는 원격 작업 중인 서버를 오래된 순으로 "서버(경과)" 로 돌려준다. min 이상 걸린 것만 본다.
func runningHosts(now time.Time, min time.Duration) []string {
	procs.Lock()
	defer procs.Unlock()
	var cs []child
	for _, c := range procs.run {
		if c.host != "" && now.Sub(c.start) >= min {
			cs = append(cs, c)
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].start.Before(cs[j].start) })
	var s []string
	for _, c := range cs {
		d := now.Sub(c.start)
		s = append(s, fmt.Sprintf("%s(%d분 %d초)", c.host, int(d.Minutes()), int(d.Seconds())%60))
	}
	return s
}

// excludeSlow 는 slowAfter 넘게 끝나지 않은 서버의 연결을 끊고 이후 작업에서 뺀다. 뺀 서버를 돌려준다.
func excludeSlow(now time.Time) []string {
	slow := runningHosts(now, slowAfter)
	procs.Lock()
	defer procs.Unlock()
	for c, i := range procs.run {
		if i.host != "" && now.Sub(i.start) >= slowAfter {
			procs.excluded[i.host] = true
			killGroup(c)
		}
	}
	return slow
}

// watchInterrupt 는 신호를 기다린다. Ctrl+C 는 3초 간격 안에서 한 번이면 실행 중인 서버를 보여 주고,
// 두 번이면 5분 넘게 응답 없는 서버를 제외하고, 세 번이면 취소한다(종료코드 130). SIGTERM·SIGHUP(세션 끊김)은 바로 취소한다.
func watchInterrupt() {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		var cc ctrlC
		for s := range ch {
			if s == os.Interrupt {
				now := time.Now()
				switch cc.press(now) {
				case 1:
					if r := runningHosts(now, 0); len(r) > 0 {
						fmt.Fprintf(os.Stderr, "\n실행 중 %d대: %s", len(r), strings.Join(r, " "))
					}
					fmt.Fprintln(os.Stderr, "\nCtrl+C 를 3초 안에 이어서: 한 번 더 = 5분 넘게 응답 없는 서버만 제외, 두 번 더 = 전체 취소 (작업은 계속 진행 중입니다)")
					continue
				case 2:
					if r := excludeSlow(now); len(r) > 0 {
						fmt.Fprintf(os.Stderr, "\n제외 %d대: %s (대상 서버에서는 작업이 계속될 수 있습니다)\n", len(r), strings.Join(r, " "))
					} else {
						fmt.Fprintln(os.Stderr, "\n5분 넘게 응답 없는 서버가 없어 제외하지 않았습니다.")
					}
					fmt.Fprintln(os.Stderr, "전체를 취소하려면 3초 안에 Ctrl+C 를 한 번 더 누르세요.")
					continue
				}
			}
			hist.cancel(cancelAll)
			fmt.Fprintln(os.Stderr, "\n취소했습니다. 이미 시작한 설치는 대상 서버에서 계속될 수 있습니다. 설치 중인 서버는 다음 실행에서 자동으로 제외합니다.")
			if n, err := unfinished.write(); err != nil {
				fmt.Fprintln(os.Stderr, "fail_list 를 쓰지 못했습니다:", err)
			} else if n > 0 {
				fmt.Fprintf(os.Stderr, "끝나지 않은 %d대를 %s 에 적었습니다. 이어서 하려면: bash gpu_install.sh %s\n", n, retryListFile, retryListFile)
			}
			os.Exit(130)
		}
	}()
}
