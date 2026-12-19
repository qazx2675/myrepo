// runner.go - preview, danger confirmation, syntax check, and the run of a command or a loop.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	commandLimit = 60 * time.Second       // for a command whose output the operator drags
	noLimit      = 365 * 24 * time.Hour   // loops and gossh
	gosshConfirm = "-dnlgjawkrdjqghkrdls" // gossh asks for the hosts again, and then y/N
)

// plan is one run before the confirmation.
type plan struct {
	label   string
	text    string   // bash text. With target, the command for that server
	target  string   // ssh target of a single command, "" = this server
	where   string   // server that the run touches, "" = this server
	servers int      // for gossh, -1 = not known
	hosts   string   // host file, for the preview
	notes   []string // warnings
	limit   time.Duration
	gossh   bool
	danger  bool
}

type runState struct {
	cancel context.CancelFunc
	start  time.Time
	label  string
	remote bool
	done   chan struct{}
}

// isGossh reports if the text is one gossh command and nothing more. gossh asks about a dangerous
// command itself, but not about a second command in the same text.
func isGossh(text string) bool {
	if !strings.HasPrefix(text, "gossh ") {
		return false
	}
	quote := rune(0)
	prev := rune(0)
	for _, r := range text {
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			}
		case prev == '\\':
			r = 0 // an escaped character has no meaning for the shell
		case r == '`' || r == '(' && prev == '$':
			return false
		case quote == '"':
			if r == '"' {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case strings.ContainsRune(";|&\n", r):
			return false
		}
		prev = r
	}
	return quote == 0
}

// withConfirm adds the confirmation option of gossh. cmdpick never answers the questions.
func withConfirm(text string) string {
	if strings.Contains(text, gosshConfirm) {
		return text
	}
	return "gossh " + gosshConfirm + strings.TrimPrefix(text, "gossh")
}

func (a *app) serverName(host string) string {
	if host == "" {
		return "지금 서버 (" + a.host + ")"
	}
	return host
}

// ready reports if a new run is possible, and shows the reason if it is not.
func (a *app) ready(gossh bool) bool {
	if a.run != nil {
		a.fail("이미 실행 중입니다. Esc 로 멈춘 뒤 다시 하십시오")
		return false
	}
	if _, err := exec.LookPath("gossh"); gossh && err != nil {
		a.fail("gossh 가 설치되어 있지 않아 여러 서버에서 실행할 수 없습니다. 다른 기능은 쓸 수 있습니다")
		return false
	}
	return true
}

// confirmRun shows the preview. A dangerous run on one server also needs the name of that server.
func (a *app) confirmRun(p plan) {
	d := &dialog{title: "미리보기: " + p.label, okLabel: "실행"}
	if p.gossh {
		n := strconv.Itoa(p.servers) + "대"
		if p.servers < 0 {
			n = "알 수 없음"
		}
		d.body = append(d.body, "대상: gossh 로 여러 서버   서버 수: "+n)
		if p.hosts != "" {
			d.body = append(d.body, "호스트 파일: "+p.hosts)
		}
	} else {
		d.body = append(d.body, "대상: "+a.serverName(p.where)+"   서버 수: 1대")
	}
	for _, n := range p.notes {
		d.body = append(d.body, "주의: "+n)
	}
	name := p.where
	if name == "" {
		name = a.host
	}
	switch {
	case p.danger && p.gossh:
		d.body = append(d.body, "위험한 명령입니다. 화면을 잠시 닫고 gossh 가 대상 서버와 y/N 을 직접 묻습니다")
	case p.danger:
		d.body = append(d.body, "위험한 명령입니다. 실행하려면 대상 이름 "+name+" 을(를) 그대로 입력하십시오")
		d.fields = []dlgField{{"대상 이름", &TextField{}}}
	}
	d.body = append(d.body, "")
	d.body = append(d.body, strings.Split(p.text, "\n")...)
	d.ok = func() string {
		if p.danger && !p.gossh && strings.TrimSpace(d.fields[0].tf.String()) != name {
			return "이름이 다릅니다. 실행하지 않았습니다: " + name
		}
		if !a.ready(p.gossh) {
			return a.msg
		}
		if p.danger && p.gossh {
			a.handOver(withConfirm(p.text))
		} else {
			a.startRun(p)
		}
		return ""
	}
	a.dlg = d
}

func (a *app) startRun(p plan) {
	KeepHostFile()
	ctx, cancel := context.WithCancel(context.Background())
	r := &runState{cancel: cancel, start: time.Now(), label: p.label,
		remote: p.where != "" || p.gossh, done: make(chan struct{})}
	a.run, a.drag = r, nil
	a.out.clearSel()
	a.focus = focus{fOut, 0}
	a.say("Esc 또는 Ctrl+C 로 멈춥니다")
	captureTimeout = p.limit // only one run at a time
	go func() {
		defer a.t.Guard()
		c := runCapture(ctx, p.target, p.text)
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
		s := "실행을 취소했습니다"
		if r.remote {
			s += ". 원격 서버의 프로세스는 계속 실행될 수 있습니다"
		}
		a.fail(s)
	case c.TimedOut:
		a.fail("60초가 지나서 명령을 멈췄습니다. 여기까지의 결과만 보입니다")
	case c.Truncated:
		a.fail("출력이 5MB 를 넘어서 잘랐습니다. 여기까지의 결과만 보입니다")
	case c.ExitCode == 127 && c.Target == "":
		a.fail("명령을 찾을 수 없습니다 (종료 코드 127). 오류 출력을 확인하십시오")
	case c.ExitCode == 255 && c.Target != "":
		a.fail("ssh 접속 또는 명령이 실패했습니다 (종료 코드 255). 오류 출력을 확인하십시오")
	case c.ExitCode != 0:
		a.fail(fmt.Sprintf("명령이 종료 코드 %d 로 끝났습니다", c.ExitCode))
	case len(c.Lines) == 0:
		a.say("명령이 끝났습니다. 출력이 없습니다")
	default:
		a.say("명령이 끝났습니다. 결과에서 필요한 글자를 드래그하십시오")
	}
}

// handOver leaves the screen and gives the terminal to gossh, which asks its own questions.
func (a *app) handOver(text string) {
	KeepHostFile()
	a.t.Suspend()
	fmt.Fprintf(a.t.out, "[cmdpick] gossh 에 터미널을 넘깁니다. gossh 의 질문에 직접 답하십시오.\n%s\n\n", text)
	cmd := exec.Command("bash", "-c", text)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.t.in, a.t.out, a.t.out
	code := exitCode(cmd.Run())
	fmt.Fprintf(a.t.out, "\n[cmdpick] gossh 가 끝났습니다 (종료 코드 %d). Enter 를 누르면 cmdpick 으로 돌아갑니다: ", code)
	b := make([]byte, 1)
	for {
		if n, err := a.t.in.Read(b); err != nil || n == 0 || b[0] == '\n' {
			break
		}
	}
	if err := a.t.Resume(); err != nil {
		a.quit, a.code = true, 1
		return
	}
	a.resize()
	a.say(fmt.Sprintf("gossh 가 종료 코드 %d 로 끝났습니다", code))
}

var bashLine = regexp.MustCompile(`line (\d+): (.*)`)

// syntaxError checks a script with bash -n. It returns "" or Korean text with the line.
func syntaxError(script string) string {
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(script + "\n")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return ""
	}
	m := bashLine.FindStringSubmatch(string(out))
	if m == nil {
		return strings.TrimSpace(string(out)) + " " + err.Error()
	}
	n, _ := strconv.Atoi(m[1])
	text := "(글의 끝)"
	if lines := strings.Split(script, "\n"); n >= 1 && n <= len(lines) {
		text = lines[n-1]
	}
	return fmt.Sprintf("%d번째 줄: %s\nbash: %s", n, text, m[2])
}

// checksOf gives an edited text and the scripts inside it that bash -n does not read by itself.
func checksOf(text string) []string {
	out := []string{text}
	if isGossh(text) {
		if w, err := splitWords(text); err == nil && len(w) > 1 {
			out = append(out, w[len(w)-1])
		}
		return out
	}
	lines := strings.Split(text, "\n")
	if i := strings.LastIndex(lines[0], "<<'"); i >= 0 {
		end := strings.TrimRight(lines[0][i+3:], "' ")
		for n := 1; n < len(lines); n++ {
			if lines[n] == end {
				out = append(out, strings.Join(lines[1:n], "\n"))
				break
			}
		}
	}
	return out
}

// loopServer gives the server of a loop that runs through ssh, "" for this server.
func loopServer(text string) string {
	w := strings.Fields(strings.SplitN(text, "\n", 2)[0])
	if len(w) == 0 || w[0] != "ssh" {
		return ""
	}
	for i := 1; i < len(w); i++ {
		switch {
		case w[i] == "--":
		case w[i] == "-o" || w[i] == "-p" || w[i] == "-i" || w[i] == "-l":
			i++
		case w[i][0] != '-':
			return strings.Trim(w[i], "'\"")
		}
	}
	return ""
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
