package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

// find 는 (x0,y0) 부터의 칸에서 글을 찾아 첫 칸의 자리를 돌려준다.
func (x *tester) find(s string, x0, y0 int) (int, int) {
	x.t.Helper()
	cells, w, h := x.scr.GetContents()
	for y := y0; y < h; y++ {
		line, cols := "", []int{}
		for i := x0; i < w; {
			r := cells[y*w+i].Runes[0]
			for range len(string(r)) {
				cols = append(cols, i)
			}
			line += string(r)
			i += runeWidth(r)
		}
		if at := strings.Index(line, s); at >= 0 {
			return cols[at], y
		}
	}
	x.t.Fatalf("화면에 없음: %q\n%s", s, x.dump())
	return 0, 0
}

func (x *tester) mouseEv(px, py int, b tcell.ButtonMask) { x.event(tcell.NewEventMouse(px, py, b, 0)) }

func (x *tester) clickAt(px, py int) {
	x.mouseEv(px, py, tcell.Button1)
	x.mouseEv(px, py, tcell.ButtonNone)
}

func (x *tester) click(s string, x0, y0 int) { x.clickAt(x.find(s, x0, y0)) }

func TestMouseTabsDatesVendors(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	for _, c := range []struct {
		label string
		tab   int
	}{{"2 서버 목록", 2}, {"3 이력", 3}, {"1 현황", 1}} {
		x.click(c.label, 0, 0)
		if x.u.tab != c.tab {
			t.Fatal(c.label, x.u.tab)
		}
	}
	x.click("2026-12-12", 0, 14)
	if x.u.filter != "2026-12-12" {
		t.Fatal("일자 줄:", x.u.filter)
	}
	x.click("] ▶", 48, 13)
	if x.u.filter != "2026-12-19" {
		t.Fatal("▶:", x.u.filter)
	}
	x.click("◀ [", 48, 13)
	x.click("◀ [", 48, 13)
	if x.u.filter != "2026-12-05" {
		t.Fatal("◀:", x.u.filter)
	}
	px, py := x.find("] ▶", 48, 13)
	x.clickAt(px+2, py) // ▶ 글자
	if x.u.filter != "2026-12-12" {
		t.Fatal("▶ 글자:", x.u.filter)
	}
}

func TestMouseRows(t *testing.T) {
	v := mockEnv(t)
	x := newTester(t, v.e, 120, 42)
	// 1번 화면은 목록이 낮아서 위쪽 줄을 누른다
	x.click("■ app-a03", 0, 28)
	if x.u.selHost != "app-a03" || x.u.dlg != nil {
		t.Fatal("1번 화면:", x.u.selHost)
	}
	x.press("2")
	x.click("■ web-b02", 0, 2)
	if x.u.selHost != "web-b02" || x.u.dlg != nil {
		t.Fatal("2번 화면:", x.u.selHost)
	}
	v.now = v.now.Add(time.Second)
	// 느린 두 번, 다른 줄을 빠르게 두 번은 Enter 가 아니다
	x.click("■ web-b02", 0, 2)
	v.now = v.now.Add(time.Second)
	x.click("■ web-b02", 0, 2)
	x.click("■ app-b01", 0, 2)
	if x.u.dlg != nil || x.u.selHost != "app-b01" || len(x.copies) != 0 {
		t.Fatal("Enter 가 실행됨", x.u.selHost)
	}
	// 키를 누른 뒤의 누름은 두 번 누름이 아니다
	x.press(tcell.KeyUp)
	x.click("■ app-b01", 0, 2)
	if x.u.dlg != nil {
		t.Fatal("키 뒤의 누름이 Enter")
	}
	x.click("■ app-b01", 0, 2)
	x.has("엔지니어 확인")
	// 대화 화면에서는 아무것도 하지 않는다
	sel := x.u.selHost
	x.mouseEv(10, 10, tcell.WheelDown)
	for y := range 42 {
		for px := 0; px < 120; px += 3 {
			x.clickAt(px, y)
		}
	}
	if x.u.dlg == nil || x.u.selHost != sel || x.u.tab != 2 || x.u.quit {
		t.Fatal("대화 화면에서 마우스가 동작함")
	}
}

func TestMouseHeldAndCopyScreen(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	x.press("2")
	ax, ay := x.find("■ web-b02", 0, 2)
	bx, by := x.find("■ app-b01", 0, 2)
	x.mouseEv(ax, ay, tcell.Button1)
	x.mouseEv(bx, by, tcell.Button1) // 누른 채
	if x.u.selHost != "web-b02" {
		t.Fatal("누른 동안 다시 동작:", x.u.selHost)
	}
	x.mouseEv(bx, by, tcell.ButtonNone) // 뗄 때는 동작하지 않는다
	if x.u.selHost != "web-b02" {
		t.Fatal("뗄 때 동작:", x.u.selHost)
	}
	x.mouseEv(bx, by, tcell.Button2)
	x.mouseEv(bx, by, tcell.Button3)
	if x.u.selHost != "web-b02" {
		t.Fatal("다른 버튼이 동작:", x.u.selHost)
	}
	// 복사 화면으로 가면 뗀 것이 오지 않는다. 돌아온 첫 누름이 먹혀야 한다
	x.press(tcell.KeyHome)
	kx, ky := x.find("s 요약", 0, 41)
	x.mouseEv(kx, ky, tcell.Button1)
	if len(x.copies) != 1 {
		t.Fatal("요약 복사 화면 없음")
	}
	x.mouseEv(bx, by, tcell.Button1)
	if x.u.selHost != "app-b01" {
		t.Fatal("복사 화면 뒤 첫 누름이 무시됨:", x.u.selHost)
	}
}

func TestMouseDoubleClickDone(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	x.press("2")
	x.click("■ web-b01", 0, 2)
	x.click("■ web-b01", 0, 2)
	if len(x.copies) != 1 || !strings.Contains(x.copies[0], "EDM") {
		t.Log(x.u.selHost, x.u.sel, x.u.msg, x.u.dlg, "\n"+x.dump())
		t.Fatal(x.copies)
	}
}

// 목록이 넘칠 때 위쪽 줄을 눌러도 줄이 밀리지 않아야 두 번 누름이 같은 서버에 닿는다.
func TestMouseScrolledList(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	x.press(tcell.KeyEnd)
	top := x.u.listTop
	if top == 0 {
		t.Fatal("목록이 넘치지 않음")
	}
	var h *hit
	for i := range x.u.mouse.hits {
		if p := &x.u.mouse.hits[i]; p.y >= 28 && p.y < 40 && p.x == 1 {
			h = p
			break
		}
	}
	px, py := h.x+5, h.y
	x.clickAt(px, py)
	name := x.u.selHost
	if x.u.listTop != top || x.u.sel == len(x.u.vis)-1 {
		t.Fatal("누른 뒤 목록이 밀림", top, x.u.listTop)
	}
	x.u.reload()
	x.u.draw()
	if x.u.listTop != top {
		t.Fatal("다시 읽은 뒤 목록이 밀림")
	}
	x.clickAt(px, py)
	if x.u.selHost != name || x.u.mouse.last != "" {
		t.Fatal("두 번 누름이 같은 서버에 닿지 않음", name, x.u.selHost)
	}
	x.press(tcell.KeyEscape) // 두 번 누름이 연 대화 화면이 있으면 닫는다
	// 갱신으로 목록이 어디에 있든 마우스로 고른 서버는 보여야 한다
	x.u.dlg, x.u.mouse.clicked = nil, true
	x.u.selHost = name
	x.u.recalc()
	for lt := range 40 {
		x.u.listTop = lt
		x.u.draw()
		x.find("■ "+name, 0, 27)
	}
}

func TestMouseWheel(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	x.mouseEv(10, 30, tcell.WheelDown)
	if x.u.sel != 3 {
		t.Fatal(x.u.sel)
	}
	x.mouseEv(10, 30, tcell.WheelUp)
	x.mouseEv(100, 5, tcell.WheelDown)  // 달력
	x.mouseEv(100, 30, tcell.WheelDown) // 상세
	if x.u.sel != 0 {
		t.Fatal(x.u.sel)
	}
	x.press("2")
	x.mouseEv(10, 5, tcell.WheelDown)
	if x.u.sel != 3 {
		t.Fatal(x.u.sel)
	}
	x.press("3")
	for len(x.u.snap.History) < 40 {
		x.u.snap.History = append(x.u.snap.History, x.u.snap.History[0])
	}
	x.u.draw()
	x.mouseEv(10, 10, tcell.WheelDown)
	if x.u.histTop != 3 || x.u.sel != 3 {
		t.Fatal(x.u.histTop, x.u.sel)
	}
	x.mouseEv(10, 35, tcell.WheelDown) // 작업 이력은 굴리지 않는다
	x.mouseEv(10, 10, tcell.WheelUp)
	if x.u.histTop != 0 {
		t.Fatal(x.u.histTop)
	}
}

func TestMouseKeyBar(t *testing.T) {
	for _, c := range []struct {
		label string
		ok    func(x *tester) bool
	}{
		{"↓ 선택", func(x *tester) bool { return x.u.sel == 0 }}, // ↓ 한 번 누른 뒤 ↑ 위치 확인은 아래에서
		{"Enter 다음", func(x *tester) bool { return x.u.dlg != nil || x.u.msg != "" || len(x.copies) == 1 }},
		{"i 이관 기록", func(x *tester) bool { _, ok := x.u.dlg.(*recordDlg); return ok }},
		{"c 요청 문구", func(x *tester) bool { return len(x.copies) == 1 }},
		{"e 엑셀 복사", func(x *tester) bool { return x.u.dlg != nil || len(x.copies) == 1 || x.u.msg != "" }},
		{"s 요약", func(x *tester) bool {
			return len(x.copies) == 1 && strings.Contains(x.copies[0], "서버 이관 현황")
		}},
		{"[ 이전일", func(x *tester) bool { return x.u.filter == "2026-12-28" }},
		{"] 다음일", func(x *tester) bool { return x.u.filter == "2026-12-05" }},
		{"r 점검", func(x *tester) bool { ok := x.u.job != nil; x.job(); return ok }},
		{"m 메모", func(x *tester) bool { _, ok := x.u.dlg.(*memoDlg); return ok }},
		{"h 완료숨김", func(x *tester) bool { return x.u.hideDone }},
		{"b 반원", func(x *tester) bool { return x.u.block }},
		{"q 종료", func(x *tester) bool { return x.u.quit }},
	} {
		x := newTester(t, mockEnv(t).e, 120, 42)
		label := c.label
		if label == "↓ 선택" {
			x.click(label, 0, 41)
			if x.u.sel != 1 {
				t.Fatal("↓", x.u.sel)
			}
			label = "↑"
		}
		x.click(label, 0, 41)
		if !c.ok(x) {
			t.Fatal(c.label, "\n"+x.dump())
		}
	}
}

func TestMouseSmallTerminal(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 100, 30)
	for y := range 30 {
		for px := 0; px < 100; px += 2 {
			x.clickAt(px, y)
		}
	}
	x.mouseEv(10, 10, tcell.WheelDown)
	if x.u.quit || x.u.dlg != nil || x.u.tab != 1 || x.u.sel != 0 {
		t.Fatal("작은 화면에서 마우스가 동작함")
	}
}

func TestSummary(t *testing.T) {
	v := mockEnv(t)
	x := newTester(t, v.e, 120, 42)
	// 다른 사용자가 점검 중이고 서버를 고치는 중이어도 된다
	b := v.open("userB")
	cl, err := b.LockCheck()
	must(t, err)
	defer cl.Release()
	hl, err := b.LockHosts("web-b02")
	must(t, err)
	defer hl.Release()
	x.press("s")
	x.press("ㄴ")
	if len(x.copies) != 2 || x.u.msg != "" {
		t.Fatal(len(x.copies), x.u.msg)
	}
	got := x.u.snap.Summary(v.now)
	t.Log("\n" + got)
	want := `서버 이관 현황 (2026-12-26 08:12)
전체 21대 · HW장애 11대 · 서비스 전 3대

[상태별]
접속 불가 7대
확인 필요 3대
인시던트 대기 1대
전 접속불가 1대
전 접속가능 2대
완료(기록필요) 1대
완료 6대
HT 불일치 1대

[서비스 일자별 완료/전체]
`
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "\n\n마지막 점검 12-26 08:00 (접속 7/14)") || !strings.Contains(x.copies[0], got) {
		t.Fatal(got)
	}
	for _, d := range x.u.snap.DateStats() {
		if strings.Count(got, "\n"+d.Date+" "+DPlus(x.u.snap.Today, d.Date)+" ") != 1 {
			t.Fatal(d.Date)
		}
	}
	for _, h := range x.u.snap.Hosts {
		if strings.Contains(got, h.Host) {
			t.Fatal("서버 이름:", h.Host)
		}
	}
	for _, r := range got {
		if r == '\t' || r >= 0x2500 && r <= 0x28ff {
			t.Fatalf("붙여넣기에 맞지 않는 글자 %q", r)
		}
	}
	files, _ := filepath.Glob(filepath.Join(v.dir, "out", "*-summary*.txt"))
	if len(files) != 2 {
		t.Fatal(files)
	}
	if saved, _ := os.ReadFile(files[0]); string(saved) != got+"\n" {
		t.Fatal(string(saved))
	}
	if empty := (&Snapshot{Today: "2026-12-26"}).Summary(v.now); !strings.HasSuffix(empty, "\n점검 기록 없음") {
		t.Fatal(empty)
	}
}

func TestKeyBarFits(t *testing.T) {
	x := newTester(t, mockEnv(t).e, 120, 42)
	d := strings.Split(strings.TrimRight(x.dump(), "\n"), "\n")
	last := d[len(d)-1]
	t.Log("\n" + last)
	if !strings.Contains(last, "s 요약") || !strings.HasSuffix(last, "q 종료") {
		t.Fatal(last)
	}
}
