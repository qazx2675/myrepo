package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 리포트 키 흐름·화면 시험. reportIO 에는 가짜를 넣는다.

type fakeRep struct {
	rules    []vendorRule
	eta      int
	warns    []string
	confErr  error
	base     *repBase
	days     int
	baseErr  error
	files    map[string]string
	saved    []string // "a|b"
	saveErr  error
	readPath string
	confArg  string
	ioCalls  int // reportIO 함수가 불린 횟수(범위 키가 파일 접근을 안 하는지 확인용)
}

func (f *fakeRep) io() reportIO {
	return reportIO{
		conf: func(p string) ([]vendorRule, int, []string, error) {
			f.confArg = p
			f.ioCalls++
			return f.rules, f.eta, f.warns, f.confErr
		},
		baseline: func(cur []repHost, rules []vendorRule, today time.Time) (*repBase, int, error) {
			f.ioCalls++
			return f.base, f.days, f.baseErr
		},
		readFile: func(p string) (string, error) {
			f.readPath = p
			f.ioCalls++
			s, ok := f.files[p]
			if !ok {
				return "", errors.New("no such file")
			}
			return s, nil
		},
		save: func(today time.Time, snap repSnapshot, a, b string) (string, error) {
			f.ioCalls++
			if f.saveErr != nil {
				return "", f.saveErr
			}
			f.saved = append(f.saved, a+"|"+b)
			return "/state/report_20261105.txt", nil
		},
	}
}

func repActions(s *sent, f *fakeRep) tuiActions {
	a := s.actions()
	a.report = f.io()
	return a
}

func newRepFake() *fakeRep {
	return &fakeRep{
		rules: []vendorRule{{Name: "HPE", Patterns: []string{"ev0*"}}},
		eta:   2,
		base:  &repBase{Label: "저장본 2026-11-04", Vendors: map[string]*repBaseVendor{"hpe": {OSDone: intp(1), LoadDone: intp(0), Unreach: intp(1), Names: []string{"ev04-긴이름서버"}, HasNames: true}}},
		days:  1,
	}
}

func typeKeys(v *viewState, st *runState, a tuiActions, s string) {
	for _, r := range s {
		press(v, st, true, a, string(r))
	}
}

func TestReportPickKeys(t *testing.T) {
	// p 는 기준 고르기 없이 바로 리포트를 보인다
	for _, k := range []string{"p", "ㅔ", "P", "ㅖ"} {
		var s sent
		f := newRepFake()
		v := viewState{}
		press(&v, sampleState(), true, repActions(&s, f), k)
		if v.Rep != repShow || len(f.saved) != 1 {
			t.Errorf("%q: Rep=%q saved=%v", k, v.Rep, f.saved)
		}
	}
	// st 가 nil 이면 아무것도 안 함
	var s sent
	v := viewState{}
	press(&v, nil, true, repActions(&s, newRepFake()), "p")
	if v.Rep != "" || v.Flash != "" {
		t.Errorf("st nil: %+v", v)
	}
	// 보기 화면에서 그 밖의 키는 닫기
	v = viewState{}
	st := sampleState()
	press(&v, st, true, repActions(&s, newRepFake()), "p", "x")
	if v.Rep != "" {
		t.Errorf("닫기: %+v", v)
	}
	// 호스트가 없으면 오류 화면, 파일 안 씀
	f := newRepFake()
	empty := sampleState()
	empty.Hosts = nil
	v = viewState{}
	press(&v, empty, true, repActions(&s, f), "p")
	if v.Rep != repErr || !strings.Contains(strings.Join(v.RepLines, ""), "호스트가 없어") || len(f.saved) != 0 {
		t.Errorf("호스트 없음: %+v", v)
	}
}

func TestReportAutoBaseline(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	st.ConfPath = "/x/new_setup.conf"
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p")
	if f.confArg != "/x/new_setup.conf" {
		t.Errorf("ConfPath 가 conf 로 안 넘어감: %q", f.confArg)
	}
	if v.Rep != repShow || len(f.saved) != 1 || v.RepPath != "/state/report_20261105.txt" || v.RepLabel != "저장본 2026-11-04" {
		t.Fatalf("저장본 있음: %+v saved=%v", v, f.saved)
	}
	if v.RepNotice != "기준: 저장본 11/4(1일 전)" {
		t.Errorf("알림=%q", v.RepNotice)
	}
	j := strings.Join(v.RepLines, "\n")
	if !strings.Contains(j, "HPE:") || !strings.Contains(j, "(전일대비 ") {
		t.Errorf("리포트 글(전일대비가 붙어야 함): %q", j)
	}
	// 어제가 아니면 n일 전
	f.days = 3
	v = viewState{}
	press(&v, st, true, a, "p")
	if v.RepLabel != "저장본 2026-11-04(3일 전)" || v.RepNotice != "기준: 저장본 11/4(3일 전)" {
		t.Errorf("label=%q notice=%q", v.RepLabel, v.RepNotice)
	}
	// 저장본 없음 = 첫 리포트: 전일대비 없이 만들고 스냅샷(저장)은 한다
	f.baseErr = errNoSnapshot
	f.saved = nil
	v = viewState{}
	press(&v, st, true, a, "p")
	if v.Rep != repShow || len(f.saved) != 1 || v.RepLabel != "" || !strings.HasPrefix(v.RepNotice, "첫 리포트입니다. 현재 상황을 기준으로 저장했습니다") {
		t.Fatalf("첫 리포트: %+v saved=%v", v, f.saved)
	}
	if strings.Contains(f.saved[0], "전일대비") || strings.Contains(f.saved[0], "전일 정보 없음") || strings.Contains(f.saved[0], "조치완료") {
		t.Errorf("첫 리포트에 전일대비가 있음: %q", f.saved[0])
	}
	// 저장이 실패하면 알림이 달라진다
	f.saveErr = errors.New("디스크 가득")
	v = viewState{}
	press(&v, st, true, a, "p")
	if v.Rep != repShow || !strings.Contains(v.RepNotice, "저장하지 못해") {
		t.Errorf("첫 리포트 저장 실패: %+v", v)
	}
	f.saveErr = nil
	// 목록 다름·읽기 실패: 오류 화면으로 막지 않고 전일대비 없이 만들고 사유를 알린다
	for _, e := range []error{
		errors.New("호스트 목록이 다릅니다. 저장본 2026-11-04 3대, 현재 4대. 저장본에만 있는 호스트 0대, 현재에만 있는 호스트 1대"),
		errors.New("저장본 report_20261104.json 을(를) 읽을 수 없습니다: 깨짐"),
	} {
		f.baseErr = e
		f.saved = nil
		v = viewState{}
		press(&v, st, true, a, "p")
		if v.Rep != repShow || len(f.saved) != 1 || !strings.Contains(v.RepNotice, e.Error()) || !strings.HasPrefix(v.RepNotice, "전일대비 없이") {
			t.Errorf("기준 실패 %q: %+v", e, v)
		}
		if strings.Contains(strings.Join(v.RepLines, "\n"), "전일대비") {
			t.Errorf("기준 실패인데 전일대비가 있음: %q", v.RepLines)
		}
	}
	// 기준을 읽는 기능 자체가 없는 경우
	a2 := repActions(&s, f)
	a2.report.baseline = nil
	v = viewState{}
	press(&v, st, true, a2, "p")
	if v.Rep != repShow || v.RepNotice == "" {
		t.Errorf("baseline 없음: %+v", v)
	}
}

func TestReportNotesAndWarns(t *testing.T) {
	var s sent
	f := newRepFake()
	f.rules = nil
	f.warns = []string{"설정 REPORT_ETA_DAYS 값 \"x\" 을(를) 읽을 수 없어 기본값 2 를 씁니다(0 이상의 정수)"}
	f.confErr = errors.New("읽기 실패")
	v := viewState{}
	press(&v, sampleState(), true, repActions(&s, f), "p")
	j := strings.Join(v.RepWarns, "\n")
	if !strings.Contains(j, "REPORT_ETA_DAYS") || !strings.Contains(j, "읽기 실패") || !strings.Contains(j, repNoVendor) {
		t.Errorf("warns=%q", j)
	}
}

func TestReportMethod2Input(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p", "c")
	if v.Rep != repInput {
		t.Fatalf("Rep=%q", v.Rep)
	}
	// 공백·대문자·한글이 그대로 들어가고, q·p 가 TUI 를 끝내거나 열지 않는다
	if press(&v, st, true, a, "q", " ", "A", "ㅂ", "p", "1") {
		t.Fatal("입력 중 q 가 TUI 를 끝냄")
	}
	if string(v.RepInput) != "q Aㅂp1" {
		t.Errorf("입력=%q", string(v.RepInput))
	}
	press(&v, st, true, a, "enter", "tab", "backspace", "backspace")
	if string(v.RepInput) != "q Aㅂp1" {
		t.Errorf("enter/tab/backspace: %q", string(v.RepInput))
	}
	press(&v, st, true, a, "up", "pgdn", "ctrl-l")
	if string(v.RepInput) != "q Aㅂp1" {
		t.Errorf("이름 있는 키가 글에 섞임: %q", string(v.RepInput))
	}
	// Esc 로 취소하면 만들어 둔 리포트 화면으로 돌아간다
	press(&v, st, true, a, "esc")
	if v.Rep != repShow || v.Flash != "취소했습니다" || len(v.RepLines) == 0 {
		t.Errorf("esc: %+v", v)
	}
	// Ctrl-C 는 끝냄
	press(&v, st, true, a, "p", "c")
	if !press(&v, st, true, a, "ctrl-c") {
		t.Errorf("ctrl-c 가 TUI 를 못 끝냄")
	}
}

const yesterday = `HPE:
    OS설치 3대 중 2대 완료, 1대 OS 설치 중 (전일대비 +0대)
    부하테스트 2대 중 1대 완료, 전일대비 +0대, 11/07 완료예정
    접속불가서버 1대 (전일대비 +0대)
        접속불가
          - ev03
`

func TestReportMethod2Flow(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p", "c")
	for _, l := range strings.Split(yesterday, "\n") {
		typeKeys(&v, st, a, l)
		press(&v, st, true, a, "enter")
	}
	press(&v, st, true, a, "ctrl-d")
	if v.Rep != repConfirm {
		t.Fatalf("Rep=%q", v.Rep)
	}
	j := strings.Join(v.RepLines, "\n")
	if !strings.Contains(j, "HPE  OS완료 2  부하완료 1  접속불가 1 (ev03)") || !strings.Contains(j, "기타  전일 정보 없음") {
		t.Errorf("확인 화면:\n%s", j)
	}
	// y -> show
	press(&v, st, true, a, "y")
	if v.Rep != repShow || len(f.saved) != 2 || v.RepLabel != "코멘트" || v.RepNotice != "기준: 코멘트" { // p 때 1번 + 코멘트 기준 다시 만들기 1번
		t.Fatalf("y: %+v", v)
	}
	if j := strings.Join(v.RepLines, "\n"); !strings.Contains(j, "(전일대비 +0대)") {
		t.Errorf("코멘트 기준 글: %q", j)
	}
	// 다른 키로는 취소(다시 만들지 않고 리포트 화면으로 돌아감). 저장은 p 때 한 번뿐이다
	f.saved = nil
	v = viewState{}
	press(&v, st, true, a, "p", "c", "x", "ctrl-d", "n")
	if v.Rep != repShow || len(f.saved) != 1 || v.Flash != "취소했습니다" || v.RepLabel == "코멘트" {
		t.Errorf("확인 취소: %+v saved=%v", v, f.saved)
	}
	if &v.RepLines[0] != &v.RepScopes[v.RepScope][0] {
		t.Errorf("취소 뒤 보이는 글이 리포트가 아님")
	}
	// 빈 코멘트: 확인 화면은 모든 벤더 전일 정보 없음, y 로 만든다
	v = viewState{}
	press(&v, st, true, a, "p", "c", "ctrl-d")
	if v.Rep != repConfirm || !strings.Contains(strings.Join(v.RepLines, "\n"), "HPE  전일 정보 없음") {
		t.Errorf("빈 코멘트: %+v", v)
	}
	press(&v, st, true, a, "y")
	if v.Rep != repShow {
		t.Errorf("빈 코멘트 y: %q", v.Rep)
	}
	// 설정에 없는 벤더 알림과 현재 목록에 없는 이름
	v = viewState{}
	press(&v, st, true, a, "p", "c")
	typeKeys(&v, st, a, "LENOVO:")
	press(&v, st, true, a, "enter")
	typeKeys(&v, st, a, "HPE:")
	press(&v, st, true, a, "enter")
	typeKeys(&v, st, a, "접속불가서버 1대")
	press(&v, st, true, a, "enter")
	typeKeys(&v, st, a, "- gone-9")
	press(&v, st, true, a, "ctrl-d")
	j = strings.Join(v.RepLines, "\n")
	if !strings.Contains(j, "알림: 설정에 없는 벤더: LENOVO") || !strings.Contains(j, "알림: 현재 목록에 없는 이름 1개") {
		t.Errorf("알림:\n%s", j)
	}
}

func TestReportAtFile(t *testing.T) {
	var s sent
	f := newRepFake()
	f.files = map[string]string{"/tmp/y.txt": yesterday}
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p", "c")
	typeKeys(&v, st, a, "@/tmp/y.txt")
	press(&v, st, true, a, "ctrl-d")
	if f.readPath != "/tmp/y.txt" || v.Rep != repConfirm || !strings.Contains(strings.Join(v.RepLines, "\n"), "OS완료 2") {
		t.Errorf("@경로: path=%q %+v", f.readPath, v)
	}
	// 없는 파일
	v = viewState{}
	press(&v, st, true, a, "p", "c")
	typeKeys(&v, st, a, "@/nope")
	press(&v, st, true, a, "ctrl-d")
	if v.Rep != repErr || !strings.Contains(v.RepLines[0], "코멘트 파일을 읽을 수 없습니다: ") {
		t.Errorf("없는 파일: %+v", v)
	}
	// 너무 긴 코멘트
	v = viewState{}
	press(&v, st, true, a, "p", "c")
	v.RepInput = []rune(strings.Repeat("a\n", 2001))
	press(&v, st, true, a, "ctrl-d")
	if v.Rep != repErr || !strings.Contains(v.RepLines[0], "너무 깁니다") {
		t.Errorf("긴 코멘트: %+v", v)
	}
}

func TestReportSaveFailureKeepsReport(t *testing.T) {
	var s sent
	f := newRepFake()
	f.saveErr = errors.New("디스크 가득")
	st := sampleState()
	v := viewState{}
	press(&v, st, true, repActions(&s, f), "p")
	if v.Rep != repShow || !strings.HasPrefix(v.RepPath, "저장 실패: 디스크 가득") || len(v.RepLines) == 0 {
		t.Fatalf("%+v", v)
	}
	frame := renderRun(st, viewState{NoColor: true, Rep: v.Rep, RepLines: v.RepLines, RepPath: v.RepPath, RepLabel: v.RepLabel, RepDate: t0}, 120, 20, t0, true)
	if !strings.Contains(frame, "저장 실패: 디스크 가득") || !strings.Contains(frame, "HPE:") {
		t.Errorf("화면:\n%s", frame)
	}
}

func TestReportTwoVersions(t *testing.T) {
	var s sent
	f := newRepFake()
	// 현재 접속불가 0대 + 기준에는 있음: 두 본
	st := sampleState()
	st.Hosts[3].Status = stDone
	v := viewState{}
	press(&v, st, true, repActions(&s, f), "p")
	j := strings.Join(v.RepLines, "\n")
	if !strings.Contains(j, repTitleA) || !strings.Contains(j, repTitleB) || len(f.saved) != 1 || !strings.Contains(f.saved[0], "|") || strings.HasSuffix(f.saved[0], "|") {
		t.Fatalf("두 본:\n%s\nsaved=%q", j, f.saved)
	}
	if strings.Contains(f.saved[0], "[본") {
		t.Errorf("제목이 파일 글에 들어감: %q", f.saved[0])
	}
	if strings.Index(j, repTitleA) > strings.Index(j, repTitleB) {
		t.Errorf("본 A 가 본 B 앞에 와야 함")
	}
}

func TestReportScroll(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p")
	v.RepLines = nil
	for i := 0; i < 50; i++ {
		v.RepLines = append(v.RepLines, "줄")
	}
	// press 는 h=20: 본문 칸 = 20-3-경고 수
	cp := repBodyCap(&v, 20)
	press(&v, st, true, a, "down")
	if v.RepScroll != 1 {
		t.Errorf("down: %d", v.RepScroll)
	}
	press(&v, st, true, a, "up", "up")
	if v.RepScroll != 0 {
		t.Errorf("up 아래로 안 내려감: %d", v.RepScroll)
	}
	press(&v, st, true, a, "pgdn")
	if v.RepScroll != cp {
		t.Errorf("pgdn: %d != %d", v.RepScroll, cp)
	}
	press(&v, st, true, a, " ")
	want := 2 * cp // 공백은 pgdn(normKey). 2*cp 가 끝을 넘으면 끝에 멈춘다
	if want > 50-cp {
		want = 50 - cp
	}
	if v.RepScroll != want {
		t.Errorf("space: %d != %d", v.RepScroll, want)
	}
	press(&v, st, true, a, "end")
	if v.RepScroll != 50-cp {
		t.Errorf("end: %d", v.RepScroll)
	}
	press(&v, st, true, a, "home")
	if v.RepScroll != 0 || v.Rep != repShow {
		t.Errorf("home: %d %q", v.RepScroll, v.Rep)
	}
	press(&v, st, true, a, "q") // 그 밖의 키는 닫힘(TUI 는 안 끝남)
	if v.Rep != "" {
		t.Errorf("닫힘: %q", v.Rep)
	}
}

// 입력 질문이 떠 있어도 리포트가 열린 동안 숫자는 칸으로 가지 않는다. 닫으면 칸 입력으로 돌아온다.
func TestReportDigitsNotToFields(t *testing.T) {
	var s sent
	f := newRepFake()
	f.baseErr = errNoSnapshot
	st := inputState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "2") // 칸에 '2'
	before := map[string]string{}
	for k, x := range v.InVals {
		before[k] = x
	}
	idx := v.InIdx
	press(&v, st, true, a, "p", "2") // 2 는 리포트의 범위 2(접속가능)
	if v.Rep != repShow || v.RepScope != 1 {
		t.Fatalf("Rep=%q scope=%d", v.Rep, v.RepScope)
	}
	press(&v, st, true, a, "z") // 닫음
	for k, x := range before {
		if v.InVals[k] != x {
			t.Errorf("칸 %s 값이 바뀜: %q -> %q", k, x, v.InVals[k])
		}
	}
	if v.InIdx != idx || v.Rep != "" {
		t.Errorf("칸 위치 %d != %d, Rep=%q", v.InIdx, idx, v.Rep)
	}
	press(&v, st, true, a, "3") // 닫은 뒤에는 칸 입력으로 돌아온다
	if v.InVals[st.Question.Inputs[v.InIdx].Key] == "" && v.InIdx == idx {
		t.Errorf("닫은 뒤 칸 입력이 안 돌아옴: %+v", v.InVals)
	}
}

func TestParseKeysCtrlD(t *testing.T) {
	if got := strings.Join(parseKeys([]byte{0x04}), ","); got != "ctrl-d" {
		t.Errorf("ctrl-d=%q", got)
	}
	if got := strings.Join(parseKeys([]byte("a\x04b")), ","); got != "a,ctrl-d,b" {
		t.Errorf("%q", got)
	}
}

func TestKeyHintsAndHelpHaveReport(t *testing.T) {
	found := false
	for _, k := range keyHints(sampleState(), viewState{}, true) {
		if k == "p 리포트" {
			found = true
		}
	}
	if !found {
		t.Errorf("keyHints 에 p 리포트 없음")
	}
	if !strings.Contains(strings.Join(helpLines(300, true), "\n"), "p  설치현황 리포트") {
		t.Errorf("helpLines 에 p 없음")
	}
}

func TestRenderReportScreens(t *testing.T) {
	st := sampleState()
	st.Updated = t0
	body := []string{"HPE:", "    OS설치 3대 중 2대 완료", "    접속불가서버 1대 (전일대비 +0대)"}
	cases := []struct {
		name string
		v    viewState
		want []string
	}{
		{"input", viewState{Rep: repInput, RepInput: []rune("HPE:\n  OS설치 3대")}, []string{
			"전날 리포트 글을 붙여넣으십시오 — Ctrl-D 완료, Esc 취소, 파일은 첫 줄에 @경로", "HPE:", "  OS설치 3대_", "2줄 입력됨"}},
		{"input-empty", viewState{Rep: repInput}, []string{"_", "0줄 입력됨"}},
		{"confirm", viewState{Rep: repConfirm, RepLines: []string{"코멘트에서 읽은 내용 (y 계속 / 다른 키 취소)", "  HPE  OS완료 2", "알림: 설정에 없는 벤더: LENOVO"}}, []string{
			"코멘트에서 읽은 내용 (y 계속 / 다른 키 취소)", "  HPE  OS완료 2", "알림: 설정에 없는 벤더: LENOVO"}},
		{"show", viewState{Rep: repShow, RepLines: body, RepLabel: "저장본 2026-11-04", RepDate: t0, RepPath: "/s/report_20261105.txt"}, []string{
			"리포트 2026-11-05 — 기준: 저장본 2026-11-04 — 판정 시각 11/05 09:00:00 — 저장: /s/report_20261105.txt",
			"HPE:", "    OS설치 3대 중 2대 완료", "    접속불가서버 1대 (전일대비 +0대)"}},
		{"err", viewState{Rep: repErr, RepLines: []string{"코멘트 파일을 읽을 수 없습니다: 경로가 없습니다"}}, []string{
			"리포트를 만들 수 없습니다", "  코멘트 파일을 읽을 수 없습니다: 경로가 없습니다", "아무 키나 누르면 닫힘"}},
	}
	for _, c := range cases {
		c.v.NoColor = true
		for _, size := range [][2]int{{100, 20}, {50, 8}, {30, 3}, {100, 1}} {
			checkFrame(t, c.name, renderRun(st, c.v, size[0], size[1], t0, true), size[0], size[1])
		}
		frame := renderRun(st, c.v, 120, 20, t0, true)
		lines := checkFrame(t, c.name, frame, 120, 20)
		for _, w := range c.want {
			found := false
			for _, l := range lines {
				if strings.TrimRight(l, " ") == w {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: 줄 %q 없음\n%s", c.name, w, frame)
			}
		}
		if strings.Contains(frame, "new_setup -run |") {
			t.Errorf("%s: 리포트 화면에 기본 화면이 섞임", c.name)
		}
	}
	// show 의 마지막 줄은 스크롤 안내 줄이다
	f := renderRun(st, viewState{NoColor: true, Rep: repShow, RepLines: body, RepDate: t0}, 120, 12, t0, true)
	if ls := strings.Split(f, "\n"); !strings.Contains(ls[len(ls)-1], "스크롤") || !strings.Contains(ls[len(ls)-1], "1-3/3줄") {
		t.Errorf("show 마지막 줄: %q", ls[len(ls)-1])
	}
}

func TestReportShowScrollWindow(t *testing.T) {
	st := sampleState()
	var body []string
	for i := 0; i < 30; i++ {
		body = append(body, "줄"+string(rune('A'+i%26)))
	}
	v := viewState{NoColor: true, Rep: repShow, RepLines: body, RepDate: t0, RepScroll: 10}
	frame := renderRun(st, v, 130, 10, t0, true)
	lines := checkFrame(t, "scroll", frame, 130, 10)
	if lines[2] != body[10] || !strings.Contains(lines[9], "11-17/30줄") {
		t.Errorf("스크롤 창:\n%s", frame)
	}
}

func TestSaveReportFiles(t *testing.T) {
	dir := t.TempDir()
	today := time.Date(2026, 11, 12, 10, 0, 0, 0, time.Local)
	snap := makeSnapshot([]repHost{{Host: "a", Vendor: "기타", Status: stDone}}, today)
	p, err := saveReportFiles(dir, today, snap, "A글\n", "B글\n")
	if err != nil || filepath.Base(p) != "report_20261112.txt" {
		t.Fatalf("%v %q", err, p)
	}
	for name, want := range map[string]string{"report_20261112.txt": "A글\n", "report_20261112_B.txt": "B글\n"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != want {
			t.Errorf("%s: %v %q", name, err, b)
		}
	}
	if _, err := readSnapshot(filepath.Join(dir, "report_20261112.json")); err != nil {
		t.Errorf("스냅샷: %v", err)
	}
	// 본이 하나가 되면 옛 _B 파일을 지운다
	if _, err := saveReportFiles(dir, today, snap, "A글\n", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "report_20261112_B.txt")); !os.IsNotExist(err) {
		t.Errorf("_B 가 안 지워짐: %v", err)
	}
	// 쓰기 실패
	if _, err := saveReportFiles(filepath.Join(dir, "없는폴더"), today, snap, "A", ""); err == nil {
		t.Errorf("없는 폴더에 쓰기가 성공함")
	}
}

func TestNewReportIOConf(t *testing.T) {
	dir := t.TempDir()
	rio := newReportIO(dir)
	// 빈 경로: 규칙 없음, 오류 없음
	r, eta, w, err := rio.conf("")
	if r != nil || eta != defaultReportETADays || w != nil || err != nil {
		t.Errorf("빈 경로: %v %d %v %v", r, eta, w, err)
	}
	// 없는 파일: 오류
	if _, _, _, err := rio.conf(filepath.Join(dir, "none.conf")); err == nil {
		t.Errorf("없는 설정 파일이 오류가 아님")
	}
	cp := filepath.Join(dir, "x.conf")
	if err := os.WriteFile(cp, []byte("VENDOR_HPE=hpe*,dl3*\nVENDOR_DELL=dell*\nREPORT_ETA_DAYS=x\nSTRESS_IGNORE_OFFLINE=zz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, eta, w, err = rio.conf(cp)
	if err != nil || len(r) != 2 || r[0].Name != "HPE" || eta != defaultReportETADays || len(w) != 1 || !strings.Contains(w[0], "REPORT_ETA_DAYS") {
		t.Errorf("conf: %v %d %v %v", r, eta, w, err)
	}
	// 저장본이 없으면 오류
	if _, _, err := rio.baseline([]repHost{{Host: "a"}}, r, time.Now()); err == nil {
		t.Errorf("저장본이 없는데 오류가 아님")
	}
	if b, err := rio.readFile(cp); err != nil || !strings.Contains(b, "VENDOR_HPE") {
		t.Errorf("readFile: %v", err)
	}
}

// p 한 번으로 범위 3개의 글이 모두 만들어진다. 1/2/3 은 미리 만든 줄 슬라이스만 바꾼다.
func TestReportScopeKeys(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	st.HostFile = "/data/^mtrn"
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p")
	if v.Rep != repShow || v.RepScope != 0 {
		t.Fatalf("%+v", v)
	}
	for i, sc := range v.RepScopes {
		if len(sc) < 3 || !strings.HasPrefix(sc[0], "[설치현황] ") || !strings.Contains(sc[0], " · mtrn · 총 ") {
			t.Errorf("범위 %d 머리줄: %q", i, sc)
		}
	}
	all := strings.Join(v.RepScopes[0], "\n")
	avail := strings.Join(v.RepScopes[1], "\n")
	unreach := strings.Join(v.RepScopes[2], "\n")
	if !strings.Contains(all, "접속불가서버") || !strings.Contains(all, "OS설치") ||
		strings.Contains(avail, "접속불가서버") || !strings.Contains(avail, "OS설치") ||
		!strings.Contains(unreach, "접속불가서버") || strings.Contains(unreach, "OS설치") {
		t.Errorf("범위별 글:\n%s\n---\n%s\n---\n%s", all, avail, unreach)
	}
	// 파일에 쓰는 글은 '모두'
	if len(f.saved) != 1 || !strings.HasPrefix(f.saved[0], strings.Join(v.RepScopes[0][:2], "\n")) {
		t.Errorf("저장한 글: %q", f.saved)
	}
	for key, want := range map[string]int{"2": 1, "3": 2, "1": 0} {
		v.RepScroll = 5
		press(&v, st, true, a, key)
		if v.Rep != repShow || v.RepScope != want || v.RepScroll != 0 || &v.RepLines[0] != &v.RepScopes[want][0] || len(v.RepLines) != len(v.RepScopes[want]) {
			t.Errorf("키 %s: scope=%d scroll=%d rep=%q", key, v.RepScope, v.RepScroll, v.Rep)
		}
	}
	// 화면: 안내줄에 현재 범위가 보인다
	press(&v, st, true, a, "2")
	v.NoColor = true
	frame := renderRun(st, v, 140, 30, t0, true)
	lines := checkFrame(t, "scope", frame, 140, 30)
	foot := lines[len(lines)-1]
	if !strings.HasPrefix(foot, "[접속가능] 1-") || !strings.Contains(foot, "1 모두 2 접속가능 3 접속불가 c 코멘트 ↑↓ 스크롤 그 외 닫기") || !strings.Contains(foot, "줄") {
		t.Errorf("안내줄: %q", foot)
	}
	// 80칸 터미널에서도 현재 범위와 줄 범위가 안내줄에 보인다
	lines80 := checkFrame(t, "scope80", renderRun(st, v, 80, 30, t0, true), 80, 30)
	if foot80 := lines80[len(lines80)-1]; !strings.HasPrefix(foot80, "[접속가능] 1-") || !strings.Contains(foot80, "줄") || displayWidth(foot80) > 80 {
		t.Errorf("80칸 안내줄: %q (%d칸)", foot80, displayWidth(foot80))
	}
	if !strings.Contains(frame, "! 기준: 저장본 11/4(1일 전)") {
		t.Errorf("기준 알림 없음:\n%s", frame)
	}
	// 한글 키 ㅊ 도 c
	press(&v, st, true, a, "ㅊ")
	if v.Rep != repInput {
		t.Errorf("ㅊ: %q", v.Rep)
	}
}

// 성능: 범위 키·스크롤은 reportIO(파일·설정)를 부르지 않고 글을 다시 만들지 않는다.
func TestReportScopeKeysNoIO(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p")
	calls, saves := f.ioCalls, len(f.saved)
	if calls == 0 || saves != 1 {
		t.Fatalf("p 때 IO 가 있어야 함: calls=%d saves=%d", calls, saves)
	}
	first := [3]*string{&v.RepScopes[0][0], &v.RepScopes[1][0], &v.RepScopes[2][0]}
	for _, k := range []string{"2", "3", "1", "2", "down", "pgdn", "up", "home", "end", "3", "1"} {
		press(&v, st, true, a, k)
		_ = renderRun(st, v, 100, 20, t0, true)
	}
	if f.ioCalls != calls || len(f.saved) != saves {
		t.Errorf("범위 키·스크롤이 IO 를 부름: %d -> %d, 저장 %d -> %d", calls, f.ioCalls, saves, len(f.saved))
	}
	if first != [3]*string{&v.RepScopes[0][0], &v.RepScopes[1][0], &v.RepScopes[2][0]} {
		t.Errorf("범위 키가 글을 다시 만들었음")
	}
}

// 코멘트 기준(c)에서 취소하면 리포트 화면으로 돌아가고 범위는 그대로다.
func TestReportCommentCancelKeepsScope(t *testing.T) {
	var s sent
	f := newRepFake()
	st := sampleState()
	v := viewState{}
	a := repActions(&s, f)
	press(&v, st, true, a, "p", "3", "c")
	if v.Rep != repInput {
		t.Fatalf("Rep=%q", v.Rep)
	}
	press(&v, st, true, a, "esc")
	if v.Rep != repShow || v.RepScope != 2 || &v.RepLines[0] != &v.RepScopes[2][0] || len(f.saved) != 1 {
		t.Errorf("%+v saved=%d", v.RepScope, len(f.saved))
	}
	// 호스트 목록을 못 읽은 첫 리포트에서도 c 는 쓸 수 있다
	f.baseErr = errNoSnapshot
	v = viewState{}
	press(&v, st, true, a, "p", "c")
	if v.Rep != repInput {
		t.Errorf("첫 리포트에서 c: %q", v.Rep)
	}
}
