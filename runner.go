// runner.go - preview, danger confirmation, syntax check, and the run of a command or a loop.
package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const commandLimit = 60 * time.Second // for a command whose output the operator drags

// plan is one run before the confirmation.
type plan struct {
	label  string
	text   string   // bash text
	notes  []string // warnings
	limit  time.Duration
	danger bool
}

type runState struct {
	cancel context.CancelFunc
	start  time.Time
	label  string
	done   chan struct{}
}

// ready reports if a new run is possible, and shows the reason if it is not.
func (a *app) ready() bool {
	if a.run != nil {
		a.fail("이미 실행 중입니다. Esc 로 멈춘 뒤 다시 하십시오")
		return false
	}
	return true
}

// confirmRun shows the preview of a dangerous command. It runs only after the name of this server is typed.
func (a *app) confirmRun(p plan) {
	d := &dialog{title: "미리보기: " + p.label, okLabel: "실행"}
	d.body = append(d.body, "대상: 지금 서버 ("+a.host+")")
	for _, n := range p.notes {
		d.body = append(d.body, "주의: "+n)
	}
	d.body = append(d.body, "위험한 명령입니다. 실행하려면 서버 이름 "+a.host+" 을(를) 그대로 입력하십시오")
	hint := "서버 이름을 그대로 입력 · 예: " + a.host + " · Enter:실행"
	if a.host == "" || strWidth(hint) > a.w-18 { // a.w-18 = cells for the hint: never cut inside the name
		hint = "위 서버 이름을 그대로 입력 · Enter:실행"
	}
	d.fields = []dlgField{{"서버 이름", &TextField{}, hint}}
	d.body = append(d.body, "")
	d.body = append(d.body, strings.Split(p.text, "\n")...)
	d.ok = func() string {
		if strings.TrimSpace(d.fields[0].tf.String()) != a.host {
			return "이름이 다릅니다. 실행하지 않았습니다: " + a.host
		}
		if !a.ready() {
			return a.msg
		}
		a.startRun(p)
		return ""
	}
	a.dlg = d
}

func (a *app) startRun(p plan) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &runState{cancel: cancel, start: time.Now(), label: p.label, done: make(chan struct{})}
	a.run, a.drag = r, nil
	a.out.clearSel()
	a.focus = focus{fOut, 0}
	a.say("Esc 또는 Ctrl+C 로 멈춥니다")
	captureTimeout = p.limit // only one run at a time
	go func() {
		defer a.t.Guard()
		c := runCapture(ctx, "", p.text)
		cancelled := ctx.Err() != nil
		close(r.done)
		a.post(func() { a.finishRun(r, c, cancelled) })
	}()
}

func (a *app) finishRun(r *runState, c Capture, cancelled bool) {
	r.cancel()
	a.run = nil
	a.out.set(c, r.label)
	switch {
	case cancelled:
		a.fail("실행을 취소했습니다")
	case c.TimedOut:
		a.fail("60초가 지나서 명령을 멈췄습니다. 여기까지의 결과만 보입니다")
	case c.Truncated:
		a.fail("출력이 5MB 를 넘어서 잘랐습니다. 여기까지의 결과만 보입니다")
	case c.ExitCode == 127 && c.Target == "":
		a.fail("명령을 찾을 수 없습니다 (종료 코드 127). 오류 출력을 확인하십시오")
	case c.ExitCode != 0:
		a.fail(fmt.Sprintf("명령이 종료 코드 %d 로 끝났습니다", c.ExitCode))
	case len(c.Lines) == 0:
		a.say("명령이 끝났습니다. 출력이 없습니다")
	default:
		a.say("명령이 끝났습니다. 결과에서 필요한 글자를 드래그하십시오")
	}
}

// withFilter makes the complete command for a capture and a filter.
func withFilter(c Capture, filter string) string {
	cmd := c.Command
	if c.Target != "" {
		cmd = "ssh " + quoteWord(c.Target) + " " + quoteBoth(cmd)
	}
	if filter == "" {
		return cmd
	}
	if !strings.Contains(cmd, "\n") {
		if s, err := pipeTo(cmd, filter, false); err == nil {
			return s
		}
	}
	return "{\n" + cmd + "\n} | " + filter // a heredoc end must stay alone on its line
}
