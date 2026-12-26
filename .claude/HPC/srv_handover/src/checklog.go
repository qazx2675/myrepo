package main

import (
	"io"
	"os"
	"strings"
	"time"
)

// 예정 점검 시각 (한국 시간).
var slots = [][2]int{{8, 0}, {14, 0}, {16, 30}}

const logTime = "2006-01-02 15:04:05"

// appendLog 는 check.log 에 점검 1회당 1줄을 남긴다. 시각은 점검을 시작한 때다.
func (e *Engine) appendLog(at time.Time, text string) error {
	f, err := os.OpenFile(e.Cfg.logPath(), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(at.In(kst).Format(logTime) + " " + strings.ReplaceAll(text, "\n", " ") + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// LogSkipped 는 다른 점검이 있어 cron 점검을 건너뛴 것을 남긴다.
func (e *Engine) LogSkipped(why error) error {
	return e.appendLog(e.now(), "자동 건너뜀 skipped ("+why.Error()+")")
}

// logTimes 는 check.log 끝부분의 점검 시각이다. 파일이 바뀐 때만 다시 읽는다. e.mu 를 가진 상태에서 부른다.
func (e *Engine) logTimes() []time.Time {
	if s := stampOf(e.Cfg.logPath()); s != e.logStamp {
		e.logStamp, e.logCache = s, e.readLogTimes()
	}
	return e.logCache
}

func (e *Engine) readLogTimes() []time.Time {
	f, err := os.Open(e.Cfg.logPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > 64<<10 {
		f.Seek(-64<<10, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	var out []time.Time
	for _, line := range strings.Split(string(b), "\n") {
		if len(line) < len(logTime) {
			continue
		}
		if t, err := time.ParseInLocation(logTime, line[:len(logTime)], kst); err == nil {
			out = append(out, t)
		}
	}
	return out
}

// missedChecks 는 최근 예정 시각 3개 중 기록이 없는 것이다. e.mu 를 가진 상태에서 부른다.
// 점검이 끝난 뒤 기록하므로 CHECK_TIMEOUT+5분까지 기다린다. 도구를 처음 쓴 때 이전의 시각은 보지 않는다.
func (e *Engine) missedChecks() []string {
	if e.state == nil {
		return nil
	}
	now := e.now().In(kst)
	var all []time.Time // 어제부터 내일까지, 오름차순
	for d := -2; d <= 1; d++ {
		day := now.AddDate(0, 0, d)
		for _, s := range slots {
			all = append(all, time.Date(day.Year(), day.Month(), day.Day(), s[0], s[1], 0, 0, kst))
		}
	}
	last := -1
	for i, t := range all {
		if !t.Add(e.Cfg.CheckTimeout + 5*time.Minute).After(now) {
			last = i
		}
	}
	var out []string
	for i := max(0, last-2); i <= last; i++ {
		t := all[i]
		if t.Before(e.state.Created) {
			continue
		}
		found := false
		for _, l := range e.logTimes() {
			if !l.Before(t.Add(-time.Minute)) && l.Before(all[i+1].Add(-time.Minute)) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, t.Format("01-02 15:04"))
		}
	}
	return out
}
