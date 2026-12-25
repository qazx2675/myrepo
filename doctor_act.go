package main

import (
	"fmt"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"gosh/internal/sess"
	"gosh/internal/width"
)

// gosh -doctor 의 두 동작: U 새 버전으로 교체(접속 유지), F 옛 세션 강제 종료.
// 화면에 보여 준 세션(PID+시작 틱)에만 하고, 신호를 보내기 직전에 sess 가 다시 확인한다.

const (
	docRed  = "\x1b[1;31m"
	docHint = "\x1b[90m"
)

type docResult struct {
	s     sess.Session
	seq   int // U: 요청 전의 번호
	at    time.Time
	text  string
	final bool
	bad   bool
}

// docRun 은 U·F 화면 하나의 상태다. 화면을 열 때마다 새로 시작한다.
type docRun struct {
	targets, others []sess.Session
	unsure          []sess.Session // 버전을 확인하지 못해 어느 쪽도 하지 않는 세션
	ran             bool
	results         []docResult
	input           []rune
	part            []byte // 나뉘어 들어온 UTF-8 글자의 앞부분
	msg             string
}

type actResult int

const (
	actNone  actResult = iota // 이 화면의 입력이 아님 (넘겨 보기 키 등)
	actTyped                  // 입력 줄이 바뀜
	actDone                   // 실행함
	actBack
	actQuit
)

// splitOld 는 이 GOSH_HOME 의 옛 세션을 교체할 수 있는 것과 없는 것으로 나눈다.
func splitOld(all []sess.Session) (can, cannot []sess.Session) {
	for _, s := range all {
		switch {
		case !s.Old || s.OtherHome || s.Unsure:
		case s.HasCap(sess.CapUpgrade):
			can = append(can, s)
		default:
			cannot = append(cannot, s)
		}
	}
	// 지금 이 세션은 맨 마지막
	sort.SliceStable(cannot, func(i, j int) bool { return !cannot[i].Current && cannot[j].Current })
	return
}

func (d *doctor) openAction(v byte) {
	can, cannot := splitOld(d.snap.Sessions)
	d.act = docRun{targets: can, others: cannot}
	if v == 'f' {
		d.act = docRun{targets: cannot, others: can}
	}
	for _, s := range d.snap.Sessions {
		if s.Unsure && !s.OtherHome {
			d.act.unsure = append(d.act.unsure, s)
		}
	}
}

func sessRow(s sess.Session, tail string, w int) string {
	return width.Truncate("  "+pad(strconv.Itoa(s.PID), 7)+" "+pad(orDash(s.User), 8)+" "+pad(orDash(s.TTY), 7)+" "+
		pad(verText(s), verWidth)+" "+tail, w)
}

func (d *doctor) actionView(v byte, w int) (out []docLine, foot []string) {
	a := &d.act
	list := func(head string, l []sess.Session) {
		out = append(out, docLine{" " + head, docBold})
		if len(l) == 0 {
			out = append(out, docLine{"  없음", docDim})
		}
		for _, s := range l {
			tail := runText(s)
			if s.Current {
				tail += "  ← 지금 이 세션"
				if v == 'f' {
					tail += " (맨 마지막에 종료)"
				}
			}
			out = append(out, docLine{sessRow(s, tail, w), ""})
		}
	}
	title := "새 버전으로 교체"
	if v == 'f' {
		title = "옛 세션 강제 종료"
	}
	out = append(out, rule("━━ "+title+" ", "━", w))
	foot = []string{"[Esc] 대시보드로   [Q] 나가기"}

	if a.ran {
		out = append(out, docLine{" 결과", docBold})
		for _, r := range a.results {
			color := ""
			if r.bad {
				color = docYellow
			}
			out = append(out, docLine{sessRow(r.s, r.text, 1<<20), color})
		}
		return out, foot
	}

	unsure := func() {
		if len(a.unsure) > 0 {
			out = append(out, docLine{"", ""})
			list("버전을 확인하지 못한 세션 (표지를 읽을 수 없음)", a.unsure)
			out = append(out, docLine{" 옛 버전인지 알 수 없어 교체·종료하지 않습니다. 직접 exit 후 다시 접속하면 됩니다.", docDim})
		}
	}
	if v == 'u' {
		list("새 버전 "+Version+" 로 바꿀 세션 (이 서버)", a.targets)
		out = append(out, docLine{" 접속과 실행 중인 작업은 그대로입니다. 프롬프트가 비어 있을 때 바뀝니다.", docDim})
		if len(a.others) > 0 {
			out = append(out, docLine{"", ""})
			list("이 방식으로 바꿀 수 없는 세션 ("+docUnknown+")", a.others)
			out = append(out, docLine{" 직접 exit 후 다시 접속해야 합니다. 강제 종료는 F 키", docDim})
		}
		unsure()
		if len(a.targets) > 0 {
			out = append(out, docLine{"", ""}, docLine{fmt.Sprintf(" 세션 %d개를 바꿀까요? [y/N]", len(a.targets)), docBold})
			foot = []string{"[Y] 바꾸기   [N·Esc] 대시보드로   [Q] 나가기"}
		}
		return out, foot
	}

	if len(a.targets) > 0 {
		out = append(out, docLine{" 아래 세션은 종료됩니다. 접속이 끊기고, 실행 중인 작업과 저장 안 한 편집 내용이 사라집니다.", docRed})
	}
	list("종료 대상", a.targets)
	if len(a.others) > 0 {
		out = append(out, docLine{fmt.Sprintf(" 교체할 수 있는 옛 세션 %d개는 뺐습니다 → U 키", len(a.others)), docDim})
	}
	unsure()
	if len(a.targets) == 0 {
		return out, foot
	}
	out = append(out, docLine{" 뒤에서 도는(&) 작업은 터미널을 닫을 때처럼 남을 수 있습니다.", docDim}, docLine{"", ""},
		docLine{" 계속하려면 종료 라고 입력:", docBold})
	if len(a.input) == 0 {
		out = append(out, docLine{"  > 종료 를 입력하고 Enter", docHint})
	} else {
		out = append(out, docLine{"  > " + string(a.input) + "_", ""})
	}
	if a.msg != "" {
		out = append(out, docLine{" " + a.msg, docYellow})
	}
	return out, []string{"[Enter] 확인   [Esc] 대시보드로   [Ctrl+C] 나가기"}
}

// actionInput 은 U·F 화면의 키를 처리한다. F 는 글자를 입력받으므로 docKeys 를 거치지 않는다 (whdfy 의 f 등).
func (d *doctor) actionInput(v byte, b []byte, redraw func()) actResult {
	a := &d.act
	if len(b) > 1 && b[0] == 0x1b {
		return actNone // 화살표 등
	}
	if a.ran || len(a.targets) == 0 || v == 'u' {
		r, _ := utf8.DecodeRune(b)
		switch unicode.ToLower(r) {
		case 'q', 'ㅂ', 'ㅃ', 3, 4:
			return actQuit
		case 0x1b:
			return actBack
		}
		if a.ran || len(a.targets) == 0 {
			return actTyped
		}
		switch unicode.ToLower(r) {
		case 'y', 'ㅛ':
			d.runUpgrade()
			return actDone
		case 'n', 'ㅜ', '\r', '\n':
			return actBack
		}
		return actTyped
	}

	b = append(a.part, b...)
	a.part = nil
	for len(b) > 0 {
		if !utf8.FullRune(b) {
			a.part = append([]byte(nil), b...)
			break
		}
		r, n := utf8.DecodeRune(b)
		b = b[n:]
		switch {
		case r == 3 || r == 4:
			return actQuit
		case r == 0x1b:
			return actBack
		case r == 0x7f || r == 8:
			if len(a.input) > 0 {
				a.input = a.input[:len(a.input)-1]
			}
		case r == 0x15:
			a.input = nil
		case r == '\r' || r == '\n':
			t := strings.TrimSpace(string(a.input))
			a.input = nil
			if t != "종료" && !strings.EqualFold(t, "whdfy") {
				a.msg = "종료 라고 입력하지 않아 아무것도 종료하지 않았습니다."
				return actTyped
			}
			a.msg = "종료하는 중입니다…"
			redraw()
			if d.runStop() {
				return actQuit
			}
			return actDone
		case unicode.IsPrint(r) && len(a.input) < 20:
			a.input = append(a.input, r)
			a.msg = ""
		}
	}
	return actTyped
}

// confirm 은 지금 다시 모아서, 화면에 보여 준 것 중 아직 같은 프로세스이고 조건도 그대로인 것만 남긴다.
func (d *doctor) confirm(v byte) (ok []sess.Session, gone []docResult) {
	can, cannot := splitOld(sess.Collect(d.opts(0)).Sessions)
	if v == 'f' {
		can = cannot
	}
	now := map[int]sess.Session{}
	for _, s := range can {
		now[s.PID] = s
	}
	for _, s := range d.act.targets {
		if n, found := now[s.PID]; found && n.Start == s.Start && n.UID == s.UID {
			ok = append(ok, n)
		} else {
			gone = append(gone, docResult{s: s, text: "그새 끝났거나 바뀌어 건드리지 않음", final: true})
		}
	}
	return
}

func (d *doctor) runUpgrade() {
	ok, res := d.confirm('u')
	for _, s := range ok {
		r := docResult{s: s, at: time.Now()}
		seq, err := sess.Request(s)
		if err != nil {
			r.text, r.final, r.bad = "요청하지 못함: "+err.Error()+" — 그대로", true, true
		}
		r.seq = seq
		res = append(res, r)
	}
	d.act.ran, d.act.results = true, res
}

// pollUpgrade 는 요청한 세션의 답을 읽는다. 아직 기다리는 것이 있으면 true.
func (d *doctor) pollUpgrade() (more bool) {
	for i := range d.act.results {
		r := &d.act.results[i]
		if r.final {
			continue
		}
		m, alive := sess.Status(r.s)
		switch {
		case !alive:
			r.text, r.final = "그새 끝남", true
		case m.Seq <= r.seq:
			r.text = "요청함"
			if time.Since(r.at) > 3*time.Second {
				r.text, r.bad = "응답 없음 — 그대로", true
			}
		case m.State == sess.StateDone:
			r.text, r.final, r.bad = "바뀜 → "+m.Version, true, false
		case strings.HasPrefix(m.State, sess.StateFailed):
			r.text, r.final, r.bad = "바꾸지 못함:"+strings.TrimPrefix(m.State, sess.StateFailed)+" — 그대로", true, true
		default:
			r.text, r.bad = "대기 중 — 프롬프트가 비면 바뀝니다", false
			if r.s.Current {
				r.text = "대기 중 — 이 화면을 닫으면 바뀝니다"
			}
		}
		more = more || !r.final
	}
	return more
}

const (
	stopWait = 5 * time.Second // gosh 는 하위 셸을 끊는 데 최대 3초를 쓴다
	killWait = time.Second
)

// stopAll 은 SIGTERM 으로 끝내고, 남으면 다시 확인한 뒤 SIGKILL 한다.
func stopAll(l []sess.Session) (res []docResult) {
	errs := make([]error, len(l))
	for i, s := range l {
		errs[i] = sess.Stop(s, false)
	}
	wait := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			left := false
			for i, s := range l {
				left = left || errs[i] == nil && sess.Alive(s)
			}
			if !left {
				return
			}
		}
	}
	wait(stopWait)
	forced := make([]bool, len(l))
	for i, s := range l {
		if errs[i] == nil && sess.Alive(s) {
			forced[i] = sess.Stop(s, true) == nil
		}
	}
	wait(killWait)
	for i, s := range l {
		r := docResult{s: s, text: "종료함", final: true}
		switch {
		case errs[i] == sess.ErrGone:
			r.text = "이미 끝남"
		case errs[i] != nil:
			r.text, r.bad = "종료하지 못함: "+errs[i].Error(), true
		case sess.Alive(s):
			r.text, r.bad = "종료하지 못함 (응답 없음)", true
		case forced[i]:
			r.text = "종료함 (응답이 없어 강제로)"
		}
		res = append(res, r)
	}
	return res
}

// runStop 은 다른 세션을 먼저 끝낸다. 지금 이 세션이 대상이면 d.last 에 남기고 true (화면을 닫은 뒤 끝낸다).
func (d *doctor) runStop() (self bool) {
	ok, res := d.confirm('f')
	var other []sess.Session
	for _, s := range ok {
		if s.Current {
			d.last = append(d.last, s)
		} else {
			other = append(other, s)
		}
	}
	d.act.ran, d.act.results = true, append(res, stopAll(other)...)
	return len(d.last) > 0
}

// stopSelf 는 화면을 닫고 터미널을 되돌린 뒤, 마지막으로 이 화면이 떠 있던 세션을 끝낸다.
func (d *doctor) stopSelf() {
	if len(d.last) == 0 {
		return
	}
	// 세션이 끝나면 우리도 HUP 을 받는다. 겹쳐 띄운 세션까지 모두 끝낼 때까지 버틴다
	signal.Ignore(syscall.SIGHUP, syscall.SIGTERM)
	for _, r := range d.act.results {
		fmt.Println(sessRow(r.s, r.text, 1<<20))
	}
	fmt.Println("[gosh] 지금 이 세션을 마지막으로 종료합니다.")
	time.Sleep(500 * time.Millisecond) // gosh 는 끝날 때 아직 옮기지 않은 출력을 버린다. 결과가 보일 시간을 준다
	stopAll(d.last)
}
