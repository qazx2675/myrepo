package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// 한글 입력 상태에서 누른 키도 같은 자리의 영문 키로 받는다.
var jamo = map[rune]rune{'ㅑ': 'i', 'ㅊ': 'c', 'ㄷ': 'e', 'ㄱ': 'r', 'ㅡ': 'm', 'ㅗ': 'h', 'ㅠ': 'b', 'ㅂ': 'q', 'ㄴ': 's'}

func (u *ui) handle(ev tcell.Event) {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		u.scr.Sync()
	case *tcell.EventPaste:
		u.pasting, u.lastCR = ev.Start(), false
	case *tcell.EventMouse:
		u.handleMouse(ev)
	case *tcell.EventKey:
		u.mouse.last = ""
		if ev.Key() == tcell.KeyCtrlC {
			u.quit = true
			return
		}
		if w, h := u.scr.Size(); w < minW || h < minH {
			return // 보이지 않는 화면을 조작하지 않는다
		}
		if u.pasting {
			u.paste(ev)
			return
		}
		u.msg = ""
		if u.dlg != nil {
			u.dlg.key(u, ev)
		} else {
			u.key(ev)
		}
	}
}

// paste 는 붙여넣은 글자를 입력칸에만 넣는다. 다른 화면에서는 버린다 (글자가 단축키로 실행되지 않게).
func (u *ui) paste(ev *tcell.EventKey) {
	cr := u.lastCR
	u.lastCR = ev.Key() == tcell.KeyEnter
	if u.dlg == nil {
		return
	}
	ed := u.dlg.editor()
	if ed == nil {
		return
	}
	switch ev.Key() {
	case tcell.KeyRune:
		ed.insert(ev.Rune())
	case tcell.KeyTab:
		ed.insert('\t')
	case tcell.KeyEnter:
		ed.insert('\n')
	case tcell.KeyCtrlJ:
		if !cr { // CRLF 는 한 번만
			ed.insert('\n')
		}
	}
}

func (u *ui) setFilter(date string) {
	u.filter = date
	u.resetSel()
}

func (u *ui) resetSel() {
	u.sel, u.listTop, u.selHost = 0, 0, ""
	u.recalc()
}

func (u *ui) stepDate(n int) {
	l := append([]string{""}, u.snap.Dates()...)
	at := 0
	for i, d := range l {
		if d == u.filter {
			at = i
		}
	}
	u.setFilter(l[(at+n+len(l))%len(l)])
}

func (u *ui) key(ev *tcell.EventKey) {
	step := func(n int) {
		if u.tab == 3 {
			u.histTop += n
		} else {
			u.move(n)
		}
	}
	switch ev.Key() {
	case tcell.KeyUp:
		step(-1)
	case tcell.KeyDown:
		step(1)
	case tcell.KeyPgUp:
		step(-10)
	case tcell.KeyPgDn:
		step(10)
	case tcell.KeyHome:
		step(-1 << 20)
	case tcell.KeyEnd:
		step(1 << 20)
	case tcell.KeyEscape:
		u.setFilter("")
	case tcell.KeyEnter:
		u.next()
	case tcell.KeyRune:
		r := ev.Rune()
		if j, ok := jamo[r]; ok {
			r = j
		}
		switch r {
		case '1', '2', '3':
			u.tab = int(r - '0')
		case '[':
			u.stepDate(-1)
		case ']':
			u.stepDate(1)
		case 'h':
			u.hideDone = !u.hideDone
			u.resetSel()
		case 'b':
			u.block = !u.block
		case 'c':
			u.request()
		case 'e':
			u.excel()
		case 'i':
			u.openRecord("")
		case 'r':
			u.check()
		case 'm':
			u.memo()
		case 's':
			u.summary()
		case 'q':
			u.askQuit()
		}
	}
}

// pick 은 선택 서버다. 이력 탭에서는 선택이 보이지 않으므로 쓰지 않는다.
func (u *ui) pick() (Host, bool) {
	if u.tab == 3 {
		u.msg = "1 또는 2 를 눌러 서버를 선택한 뒤 쓰세요"
		return Host{}, false
	}
	return u.cur()
}

func (u *ui) askQuit() {
	if u.job == nil {
		u.quit = true
		return
	}
	u.dlg = &textDlg{title: u.job.name + " 중입니다", body: "지금 종료하면 진행 중인 작업(" + u.job.name + ")을 중단합니다. 상태는 바뀌지 않습니다.",
		buttons: []button{{"종료", func(u *ui) { u.quit = true }}, {"계속 (Esc)", (*ui).closeDlg}}, focus: 1}
}

func (u *ui) memo() {
	h, ok := u.pick()
	if !ok {
		return
	}
	l, err := u.e.LockHosts(h.Host)
	if err != nil {
		u.msg = err.Error()
		return
	}
	u.reload() // 잠근 뒤의 최신 메모
	for _, v := range u.snap.Hosts {
		if v.Host == h.Host {
			h = v
		}
	}
	u.dlg = &memoDlg{host: h.Host, ed: newEditor(h.Memo, false), locks: l}
}

// lockCheck 는 점검 잠금을 잡는다. 못 잡으면 이유를 돌려준다.
func (u *ui) lockCheck() (*CheckLock, string) {
	if u.job != nil {
		return nil, "이 화면에서 " + u.job.name + " 중입니다"
	}
	l, err := u.e.LockCheck()
	if err != nil {
		return nil, err.Error()
	}
	return l, ""
}

func (u *ui) check() {
	l, why := u.lockCheck()
	if l == nil {
		u.msg = why
		return
	}
	u.startJob("점검", fmt.Sprintf(" · 대상 %d대", len(u.snap.Targets())), func(ctx context.Context) func() {
		rep := u.e.RunCheck(ctx, l, "수동")
		return func() {
			u.queue = append(u.queue, func() {
				u.dlg = &textDlg{title: "점검 결과 · 이전 점검과 달라진 것", body: rep.Text(), buttons: []button{closeButton}}
			})
		}
	})
}

func (u *ui) request() {
	if u.job != nil {
		u.msg = "이 화면에서 " + u.job.name + " 중입니다"
		return
	}
	text, err := u.e.ConfirmRequest()
	u.reload()
	if err != nil {
		u.msg = err.Error()
		return
	}
	u.copyText("confirm", "확인 요청 문구", nil, text, nil)
}

func (u *ui) excel() {
	name := ""
	if h, ok := u.cur(); ok && u.tab != 3 {
		name = h.Host
	}
	one, today := u.snap.ExcelChoice(name)
	switch {
	case one != nil && len(today) > 0 && !(len(today) == 1 && today[0].Host == one.Host):
		u.dlg = &textDlg{title: "어느 것을 복사할까요?", buttons: []button{
			{one.Host + " 1줄", func(u *ui) { u.closeDlg(); u.excelText([]Host{*one}) }},
			{fmt.Sprintf("오늘 기록 %d줄", len(today)), func(u *ui) { u.closeDlg(); u.excelText(today) }},
		}}
	case one != nil:
		u.excelText([]Host{*one})
	case len(today) > 0:
		u.excelText(today)
	default:
		u.msg = "완료 서버를 선택하거나 i 로 이관 기록을 먼저 넣으세요"
	}
}

func (u *ui) excelText(list []Host) {
	after := []string{"줄 순서 (복사하지 않는 안내)"}
	for i, h := range list {
		after = append(after, fmt.Sprintf("%d번째 줄 = %s  (%s, %s %s)", i+1, h.Host, h.Date, h.Vendor, h.Model))
	}
	if len(list) > 1 {
		after = append(after, "주의: EDM의 행이 이 순서로 붙어 있지 않으면 한 줄씩 붙여넣으세요.")
	}
	u.copyText("excel", "EDM 문서 기록 안내", []string{
		"EDM 문서 가장 끝의 3개 셀(서비스 투입 여부 · 인시던트명 · 이관 일자)에 붙여넣습니다.",
		"첫 번째 셀을 선택하고 Ctrl+V 하세요. 값 사이는 탭입니다.",
	}, ExcelText(list), after)
}

// summary 는 s 키다. 잠금 없이 지금 화면의 값을 글로 보인다.
func (u *ui) summary() {
	u.copyText("summary", "현황 요약", nil, u.snap.Summary(u.e.now()), nil)
}

// next 는 Enter: 선택 서버의 다음 단계.
func (u *ui) next() {
	h, ok := u.pick()
	if !ok {
		return
	}
	switch h.Status {
	case Need, Done:
		u.excelText([]Host{h})
	case Plan, PlanOK:
		u.msg = "서비스 전입니다. 서비스일자 다음 날부터 HW장애로 봅니다"
	case Down:
		u.msg = "접속이 안 되는 서버입니다. r 로 점검하세요"
	case Ready:
		l, err := u.e.LockHosts(h.Host)
		if err != nil {
			u.msg = err.Error()
			return
		}
		u.dlg = &textDlg{title: "엔지니어 확인", body: h.Host + " 의 조치가 끝났다고 확인받았습니까?", locks: l, buttons: []button{
			{"확인 완료", func(u *ui) {
				err := u.e.ConfirmEngineer(l, h.Host)
				u.closeDlg()
				if err != nil {
					u.msg = err.Error()
				}
			}},
			{"아직 (Esc)", (*ui).closeDlg},
		}}
	case Incident:
		u.ask()
	}
}

// ask 는 인시던트 대기 서버 전체의 HT 를 조사하고, 모두 일치하면 가동 요청 코멘트를 출력한 뒤 인시던트명을 받는다.
// 두 사람이 같은 요청을 만들지 않도록 처음부터 끝까지 수정 잠금을 가진다.
func (u *ui) ask() {
	waiting := func() (names []string) {
		// 화면 목록과 같은 조건(서비스일자 선택)으로 고른다. 보이지 않는 서버에는 저장하지 않는다
		for _, h := range u.snap.Visible(u.filter, u.hideDone) {
			if h.Status == Incident {
				names = append(names, h.Host)
			}
		}
		return names
	}
	names := waiting()
	locks, err := u.e.LockHosts(names...)
	if err != nil {
		u.msg = err.Error()
		return
	}
	u.reload() // 잠그기 직전에 다른 사용자가 저장했을 수 있다
	if !slices.Equal(names, waiting()) {
		locks.Release()
		u.msg = "다른 사용자가 방금 상태를 바꿨습니다. 목록을 확인하고 다시 누르세요"
		return
	}
	cl, why := u.lockCheck()
	if cl == nil {
		locks.Release()
		u.msg = why
		return
	}
	stop := func(u *ui) {
		if u.job != nil {
			u.job.cancel()
		}
		u.closeDlg()
		u.msg = "HT 조사를 중단했습니다"
	}
	wait := &textDlg{title: askTitle(len(names)), body: fmt.Sprintf("%d대의 HT 를 조사하고 있습니다...", len(names)), locks: locks, esc: stop, buttons: []button{{"중단 (Esc)", stop}}}
	u.dlg = wait
	u.startJob("HT 조사", "", func(ctx context.Context) func() {
		rep := u.e.RunHT(ctx, cl, names)
		return func() {
			if u.dlg != wait {
				return // 중단했다
			}
			if rep.Text == "" {
				u.closeDlg()
				u.dlg = &textDlg{title: askTitle(len(names)), body: rep.Message(), buttons: []button{closeButton}}
				return
			}
			d := &askDlg{hosts: names, comment: rep.Text, ed: newEditor("", false), locks: locks}
			u.dlg = d
			d.print(u)
		}
	})
}

func (u *ui) openRecord(text string) {
	u.dlg = &recordDlg{ed: newEditor(text, true), locks: map[string]*HostLocks{}, dirty: true}
}

// showRecord 는 기록 결과를 보이고, 저장한 서버의 HT 를 조사해 결과를 채운다. left 는 다시 입력할 줄이다.
func (u *ui) showRecord(res RecordResult, left string) {
	var saved []string // 같은 서버를 두 번 쓴 입력도 한 번만 조사한다
	seen := map[string]bool{}
	for _, h := range res.Saved {
		if !seen[h] {
			seen[h] = true
			saved = append(saved, h)
		}
	}
	d := &textDlg{title: "이관 기록 결과"}
	fill := func(tailText string, extra ...button) {
		d.body = strings.Join(res.Text(u.snap), "\n")
		if tailText != "" {
			d.body += "\n\n" + tailText
		}
		d.buttons, d.focus = extra, 0
		if left != "" {
			d.buttons = append(d.buttons, button{"남은 줄 고쳐서 다시 입력", func(u *ui) { u.closeDlg(); u.openRecord(left) }})
		}
		d.buttons = append(d.buttons, closeButton)
	}
	u.dlg = d
	if len(saved) == 0 {
		fill("")
		return
	}
	var run func(u *ui)
	run = func(u *ui) {
		retry := button{"HT 다시 조사", run}
		cl, why := u.lockCheck()
		if cl == nil {
			fill("이관 기록은 저장했습니다. HT 는 조사하지 못했습니다: "+why, retry)
			return
		}
		u.startJob("HT 조사", "", func(ctx context.Context) func() {
			rep := u.e.RunRecordHT(ctx, cl, saved)
			return func() {
				if rep.Text == "" {
					fill(rep.Message(), retry)
				} else {
					var note []string
					if n := rep.Note(); n != "" {
						note = []string{n}
					}
					show := func(u *ui) { u.copyText("ask", "서비스 가동 요청 코멘트", note, rep.Text, nil) }
					fill(strings.Join(append(note, rep.Text), "\n\n"), button{"코멘트 출력 (복사용)", show})
					if u.dlg == d {
						show(u)
					}
				}
				if u.dlg != d { // 닫았으면 다른 화면이 끝난 뒤 보인다
					u.queue = append(u.queue, func() { u.dlg = d })
				}
			}
		})
		fill(fmt.Sprintf("%d대의 HT 를 조사하고 있습니다... (닫아도 계속하고, 끝나면 결과를 보입니다)", len(saved)))
	}
	run(u)
}
