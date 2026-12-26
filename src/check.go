package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	marker    = "__SH_OK__"
	remoteCmd = `echo __SH_OK__; env LANG=C lscpu | grep "^Thread(s) per core"`
	threadKey = "Thread(s) per core:"
)

// probe 는 gossh 한 번의 결과다.
type probe struct {
	ok      map[string]string // 접속된 host -> HT "ON" | "OFF" | "?"
	partial bool              // 시간 제한 등으로 끊겨서, 결과 없는 서버는 모른다
	why     string            // partial 인 이유
	warn    string            // 점검은 했지만 알려야 할 것
}

// jumpSink 는 gossh 표준 오류에서 점프 서버 자체의 실패 안내만 찾는다. 이때도 gossh 는 0 으로 끝난다.
// 줄마다 maxErrLine 바이트까지만 가지고 있는다.
type jumpSink struct {
	buf []byte
	why string
}

const (
	maxErrLine = 512
	jumpTag    = "[점프] "
)

func (s *jumpSink) Write(p []byte) (int, error) {
	for _, c := range p {
		if c == '\n' {
			s.line()
		} else if len(s.buf) < maxErrLine {
			s.buf = append(s.buf, c)
		}
	}
	return len(p), nil
}

func (s *jumpSink) line() {
	// 색 코드가 앞뒤에 붙을 수 있다. "[점프] 점프 서버 접속 실패: ..." 와 "[점프] 점프 서버가 TCP 포워딩을 ..." 이 실패 안내다
	l := ansiRe.ReplaceAllString(strings.ToValidUTF8(string(s.buf), ""), "")
	s.buf = s.buf[:0]
	if t, ok := strings.CutPrefix(strings.TrimSpace(l), jumpTag); ok && s.why == "" && strings.HasPrefix(t, "점프 서버") {
		s.why = t
	}
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// lineSink 는 gossh 표준 출력을 줄 단위로 읽어, 끊겨도 그 전 결과가 남게 한다.
type lineSink struct {
	buf     []byte
	want    map[string]bool
	marked  map[string]bool
	threads map[string]int
}

func (s *lineSink) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	for {
		i := strings.IndexByte(string(s.buf), '\n')
		if i < 0 {
			return len(p), nil
		}
		s.line(string(s.buf[:i]))
		s.buf = s.buf[i+1:]
	}
}

func (s *lineSink) line(l string) {
	host, text, ok := strings.Cut(strings.TrimRight(l, "\r"), ": ")
	if !ok || !s.want[host] {
		return
	}
	text = strings.TrimSpace(text)
	if text == marker {
		s.marked[host] = true
	} else if v, ok := strings.CutPrefix(text, threadKey); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			s.threads[host] = n
		}
	}
}

// gossh 는 hosts 를 한 번에 조사한다. 오류면 어떤 상태도 바꾸면 안 된다.
func (e *Engine) gossh(ctx context.Context, hosts []string) (probe, error) {
	// 점검 잠금을 가진 상태라서 남아 있는 run-* 는 죽은 실행의 것이다
	old, _ := filepath.Glob(filepath.Join(e.Cfg.tmpDir(), "run-*"))
	for _, d := range old {
		os.RemoveAll(d)
	}
	dir, err := os.MkdirTemp(e.Cfg.tmpDir(), "run-*")
	if err != nil {
		return probe{}, err
	}
	defer os.RemoveAll(dir)
	list := filepath.Join(dir, "hosts")
	if err := os.WriteFile(list, []byte(strings.Join(hosts, "\n")+"\n"), 0o644); err != nil {
		return probe{}, err
	}
	args := []string{"-w", list, "-t", "10"}
	warn := ""
	jump, _, err := e.Cfg.sharedJump()
	if err != nil {
		warn = confName + " 에 점프 서버를 저장하지 못했습니다: " + err.Error()
	}
	if jump != "" {
		args = append(args, "-J", jump)
	}
	if e.Cfg.User != "" {
		args = append(args, "-u", e.Cfg.User)
	}
	args = append(args, remoteCmd)

	sink := &lineSink{want: map[string]bool{}, marked: map[string]bool{}, threads: map[string]int{}}
	for _, h := range hosts {
		sink.want[h] = true
	}
	run, cancel := context.WithTimeout(ctx, e.Cfg.CheckTimeout)
	defer cancel()
	cmd := exec.CommandContext(run, e.Cfg.Gossh, args...)
	cmd.Dir = dir // gossh 가 여기에 *_res_off 를 쓴다
	cmd.Stdout = sink
	esink := &jumpSink{}
	cmd.Stderr = esink
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return probe{}, fmt.Errorf("gossh 를 실행할 수 없습니다: %v", err)
	}
	werr := cmd.Wait()
	if len(sink.buf) > 0 {
		sink.line(string(sink.buf))
	}
	esink.line()
	if ctx.Err() != nil {
		return probe{}, errors.New("점검을 중단했습니다")
	}

	p := probe{ok: map[string]string{}, warn: warn}
	for h := range sink.marked {
		p.ok[h] = "?"
		if n, ok := sink.threads[h]; ok {
			p.ok[h] = "OFF"
			if n > 1 {
				p.ok[h] = "ON"
			}
		}
	}
	var exit *exec.ExitError
	switch {
	case run.Err() != nil:
		p.partial, p.why = true, "시간 제한으로 중단"
	case esink.why != "":
		p.partial, p.why = true, esink.why
	case errors.As(werr, &exit) && !exit.Exited(): // 신호로 죽음
		p.partial, p.why = true, "gossh 가 강제로 종료됨"
	case werr != nil && !errors.Is(werr, exec.ErrWaitDelay) && len(p.ok) == 0:
		return probe{}, fmt.Errorf("gossh 가 실패했습니다: %v", werr)
	}
	return p, nil
}

// CheckReport 는 '점검 결과 · 이전 점검과 달라진 것' 이다.
type CheckReport struct {
	Target, OK, Same int
	On, Off          []string // "host  (일자, 서비스 전|HW장애)"
	Unknown          int      // 확인하지 못한 서버 (상태 유지)
	Why              string   // 확인하지 못한 이유: 시간 제한, 점프 서버 접속 실패 ...
	Warn             []string // 점검 결과와 별개로 실패한 것 (check.log 기록 등)
	Err              error    // 있으면 상태를 바꾸지 않았다
}

// listFormat 은 목록 오류 안내에 붙이는 servers.txt 양식이다.
const listFormat = "서비스일자, 모델, 벤더, hostname, 업무, 사업부, HT(ON|OFF), 투입여부(Y|N), 비고(생략 가능)"

// listError 는 목록 파일에 오류가 있어 점검을 중단한 것이다. 이전 목록은 점검하지 않는다.
type listError []string

// Error 는 check.log 에 남는 한 줄이다.
func (l listError) Error() string {
	s := "servers.txt 오류로 점검 중단: " + l[0]
	if len(l) > 1 {
		s += fmt.Sprintf(" 외 %d건", len(l)-1)
	}
	return s + " / 양식에 맞게 고치세요: " + listFormat
}

// text 는 화면과 check 명령에 보이는 안내다.
func (l listError) text() string {
	out := []string{"점검 중단: servers.txt 에 오류가 있습니다. 아무 서버에도 접속하지 않았고 상태는 바꾸지 않았습니다."}
	for _, e := range l {
		out = append(out, "  "+e)
	}
	return strings.Join(append(out, "",
		"아래 양식에 맞게 고친 뒤 다시 점검하세요.",
		"  "+listFormat,
		"  구분은 탭 또는 쉼표, 저장은 UTF-8",
		"  예) 2026-12-01,R650,DELL,example-web01,웹,A사업부,OFF,N"), "\n")
}

func (r CheckReport) Text() string {
	var bad listError
	if errors.As(r.Err, &bad) {
		return strings.Join(append([]string{bad.text()}, r.Warn...), "\n")
	}
	if r.Err != nil {
		return strings.Join(append([]string{"점검 실패: " + r.Err.Error() + " (상태는 바꾸지 않았습니다)"}, r.Warn...), "\n")
	}
	out := []string{fmt.Sprintf("대상 %d대 (서비스 전 일자는 전체, 지난 일자는 HW장애만) · 접속 %d대", r.Target, r.OK)}
	if r.Why != "" {
		out = append(out, r.Why, fmt.Sprintf("결과가 없는 %d대는 확인하지 못해 이전 상태를 유지합니다", r.Unknown))
	}
	out = append(out, r.Warn...)
	out = append(out, fmt.Sprintf("새로 접속됨 %d대", len(r.On)))
	for _, x := range r.On {
		out = append(out, "  "+x)
	}
	out = append(out, fmt.Sprintf("접속 끊김 %d대", len(r.Off)))
	for _, x := range r.Off {
		out = append(out, "  "+x)
	}
	return strings.Join(append(out, fmt.Sprintf("변화 없음 %d대", r.Same)), "\n")
}

// RunCheck 는 점검 대상 전체를 한 번 점검하고 l 을 푼다. 오래 걸리므로 화면은 goroutine 에서 부른다.
// kind 는 "자동"(check 명령) 또는 "수동"(화면 r).
func (e *Engine) RunCheck(ctx context.Context, l *CheckLock, kind string) (rep CheckReport) {
	defer l.Release()
	start := e.now()
	defer func() {
		status := fmt.Sprintf("완료 대상 %d 접속 %d", rep.Target, rep.OK)
		if rep.Why != "" {
			status = fmt.Sprintf("일부 미확인 대상 %d 접속 %d 미확인 %d (%s)", rep.Target, rep.OK, rep.Unknown, rep.Why)
		}
		if rep.Err != nil {
			status = "실패 " + rep.Err.Error()
		}
		if err := e.appendLog(start, kind+" "+status); err != nil {
			rep.Warn = append(rep.Warn, "check.log 에 기록하지 못했습니다: "+err.Error())
		}
	}()

	s := e.read()
	if s.StateErr != "" {
		rep.Err = errors.New(s.StateErr)
		return rep
	}
	if len(s.ListErrs) > 0 {
		rep.Err = listError(s.ListErrs)
		return rep
	}
	if len(s.Hosts) == 0 {
		rep.Err = errors.New("목록에 서버가 없습니다")
		return rep
	}
	var names []string
	for _, h := range s.Targets() {
		names = append(names, h.Host)
	}
	p := probe{ok: map[string]string{}}
	if len(names) > 0 {
		var err error
		if p, err = e.gossh(ctx, names); err != nil {
			rep.Err = err
			return rep
		}
	}

	// 점검하는 동안 사용자가 바꾼 값은 건드리지 않도록, 새로 읽은 상태에 접속 결과만 적용한다
	err := e.apply(func(st *State) error {
		rep = CheckReport{Why: p.why}
		if p.warn != "" {
			rep.Warn = []string{p.warn}
		}
		today, at := e.today(), e.stamp()
		for _, name := range names {
			rec, ok := inList(st, name)
			if !ok {
				continue
			}
			rep.Target++
			ht, up := p.ok[name]
			was := rec.Reach
			switch {
			case up:
				rec.Reach, rec.SeenAt = true, at
				if ht != "?" || rec.HTReal == "" { // Thread 줄이 없으면 알고 있던 HT 를 유지한다
					rec.HTReal = ht
				}
			case p.partial:
				rep.Unknown++
			default:
				rec.Reach = false
			}
			if rec.Reach {
				rep.OK++
			}
			if rec.Reach == was {
				rep.Same++
				continue
			}
			why := "HW장애"
			if days(today, rec.Info.Date) < 1 {
				why = "서비스 전"
			}
			item := fmt.Sprintf("%s  (%s, %s)", name, rec.Info.Date, why)
			if rec.Reach {
				rep.On = append(rep.On, item)
				e.hist(st, name, "접속 확인") // 전체 작업 이력에는 아래 요약 한 줄만 남긴다
			} else {
				rep.Off = append(rep.Off, item)
				e.hist(st, name, "접속 끊김")
			}
		}
		st.LastCheck = &LastCheck{at, rep.Target, rep.OK}
		st.Log = append(st.Log, fmt.Sprintf("%s %s 점검: 대상 %d대, 접속 %d대", at, kind, rep.Target, rep.OK))
		return nil
	})
	if err != nil {
		rep = CheckReport{Err: err}
	}
	return rep
}

// HTReport 는 HT 조사와 서비스 가동 요청 코멘트다.
type HTReport struct {
	Hosts []string
	Text  string   // 모두 일치할 때만 있다
	Bad   []string // 일치하지 않거나 확인하지 못한 서버 "host: HT ..."
	Skip  []string // 조사하는 사이 이관 기록이 취소되어 뺀 서버
	Why   string   // 확인하지 못한 이유 (점프 서버 접속 실패 ...)
	Err   error    // 조사 실패. 상태를 바꾸지 않았다
}

// Note 는 뺀 서버 안내다. 없으면 "".
func (r HTReport) Note() string {
	if len(r.Skip) == 0 {
		return ""
	}
	return "이관 기록이 취소되어 뺀 서버: " + strings.Join(r.Skip, ", ")
}

// Message 는 코멘트를 만들지 않은 이유다.
func (r HTReport) Message() string {
	if r.Err != nil {
		return "HT 조사 실패: " + r.Err.Error()
	}
	var out []string
	if len(r.Bad) > 0 {
		out = append(out, "HT 가 일치하지 않아 코멘트를 만들지 않았습니다.")
		if r.Why != "" {
			out = append(out, r.Why)
		}
		out = append(out, r.Bad...)
	}
	if n := r.Note(); n != "" {
		out = append(out, n)
	}
	return strings.Join(out, "\n")
}

// RunHT 는 hosts 의 HT 를 조사해 저장하고, 모두 목록과 같으면 가동 요청 코멘트를 만든다. l 을 푼다.
// 접속 상태는 바꾸지 않는다.
func (e *Engine) RunHT(ctx context.Context, l *CheckLock, hosts []string) HTReport {
	return e.runHT(ctx, l, hosts, false)
}

// RunRecordHT 는 이관 기록 뒤의 RunHT 다. 그 사이 기록이 취소된 서버는 빼고 Skip 에 남긴다.
func (e *Engine) RunRecordHT(ctx context.Context, l *CheckLock, hosts []string) HTReport {
	return e.runHT(ctx, l, hosts, true)
}

func (e *Engine) runHT(ctx context.Context, l *CheckLock, hosts []string, recorded bool) (rep HTReport) {
	defer l.Release()
	s := e.read()
	var names, skip []string
	for _, n := range hosts {
		h, ok := s.Host(n)
		switch {
		case ok && recorded && h.IDate == "":
			skip = append(skip, n)
		case ok:
			names = append(names, n)
		}
	}
	if len(names) == 0 && len(skip) > 0 {
		rep.Skip = skip
		return rep
	}
	if len(names) == 0 {
		rep.Err = errors.New("대상 서버가 없습니다")
		return rep
	}
	p, err := e.gossh(ctx, names)
	if err != nil {
		rep.Err = err
		return rep
	}
	var list []string
	err = e.apply(func(st *State) error {
		rep, list = HTReport{Skip: slices.Clone(skip), Why: p.why}, nil
		for _, name := range names {
			rec, ok := inList(st, name)
			if !ok {
				continue
			}
			if recorded && rec.IDate == "" { // 조사하는 동안 취소했다
				rep.Skip = append(rep.Skip, name)
				continue
			}
			rep.Hosts = append(rep.Hosts, name)
			got, up := p.ok[name]
			if !up {
				got = "?"
			}
			if up || !p.partial {
				rec.HTReal = got
			}
			h := Host{Row: rec.Info, HostData: HostData{HTReal: got}}
			if got != h.HT {
				rep.Bad = append(rep.Bad, name+": HT "+h.HTText())
			}
			list = append(list, h.Host+"|"+h.Job+"|"+h.BU)
		}
		return nil
	})
	if err == nil && len(rep.Bad) == 0 && len(list) > 0 {
		rep.Text, err = e.render("ask.txt", askTemplate, list)
	}
	if err != nil {
		rep.Err = err
	}
	return rep
}
