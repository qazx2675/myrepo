package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/transform"
)

func simUI(t *testing.T, items []Item, state string, w, h int) (*ui, tcell.SimulationScreen) {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Fini)
	s.SetSize(w, h)
	u := newUI(s, items, "/가상/run.sh → /가상/run.txt", state)
	u.draw()
	return u, s
}

func newDemoUI(t *testing.T, w, h int) (*ui, tcell.SimulationScreen) {
	t.Helper()
	return simUI(t, demoItems(t), filepath.Join(t.TempDir(), "st.json"), w, h)
}

// dump 은 화면 글자를 줄 단위로 돌려준다. 두 칸 글자의 뒷칸은 건너뛴다.
func dump(s tcell.SimulationScreen) string {
	cells, w, h := s.GetContents()
	var b strings.Builder
	for y := 0; y < h; y++ {
		var l strings.Builder
		for x := 0; x < w; {
			r := cells[y*w+x].Runes
			if len(r) == 0 {
				r = []rune{' '}
			}
			l.WriteString(string(r))
			x += max(1, runewidth.RuneWidth(r[0]))
		}
		b.WriteString(strings.TrimRight(l.String(), " ") + "\n")
	}
	return b.String()
}

func key(u *ui, k tcell.Key) bool {
	q := u.handle(tcell.NewEventKey(k, 0, tcell.ModNone))
	u.draw()
	return q
}

func typ(u *ui, text string) (quit bool) {
	for _, r := range text {
		quit = u.handle(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)) || quit
	}
	u.draw()
	return quit
}

func wants(t *testing.T, s tcell.SimulationScreen, subs ...string) {
	t.Helper()
	d := dump(s)
	for _, x := range subs {
		if !strings.Contains(d, x) {
			t.Fatalf("화면에 %q 없음:\n%s", x, d)
		}
	}
}

func lacks(t *testing.T, s tcell.SimulationScreen, x string) {
	t.Helper()
	if d := dump(s); strings.Contains(d, x) {
		t.Fatalf("화면에 %q 있음:\n%s", x, d)
	}
}

func TestTUIFirstScreen(t *testing.T) {
	_, s := newDemoUI(t, 120, 36)
	wants(t, s, "[ ] 1 selinux", "[ ] 2 chrony", "[ ] 3 ulimit", "[ ] 4 ldap", "[ ] 5 kdump",
		"5개 · 선택 0", "check_selinux.sh (읽기 전용)", "설정 파일", "명령어", "기준값", "출력 문구",
		"1 selinux | /etc/selinux/config | SELINUX=disabled", "Space 고르기", "Esc 처음 화면", "q 종료")
	t.Log("\n" + dump(s))
}

func TestTUIPrompt(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	typ(u, " ")
	key(u, tcell.KeyDown)
	key(u, tcell.KeyDown)
	typ(u, " m")
	typ(u, "soft/hard 둘 다 확인q")
	key(u, tcell.KeyBackspace2)
	key(u, tcell.KeyEnter)
	wants(t, s, "[x] 3 ulimit ✎", "메모: soft/hard 둘 다 확인")
	want := `아래 체크를 bash로 작성. 스크립트마다 뼈대 통일.
정상=OK, 비정상=FAIL 항목 값
1 selinux | /etc/selinux/config | SELINUX=disabled
3 ulimit | /etc/security/limits.conf | nofile>=65536
메모 3: soft/hard 둘 다 확인`
	if got := u.prompt(); got != want {
		t.Fatalf("got:\n%s", got)
	}
	typ(u, "ㅔ")
	wants(t, s, append(strings.Split(want, "\n"), "옮겨 적을 프롬프트", "5줄 · ")...)
	lacks(t, s, "? 표시는")
	t.Log("\n" + dump(s))
}

func TestTUIUnknown(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	for i := 0; i < 4; i++ {
		key(u, tcell.KeyDown)
	}
	typ(u, "p")
	wants(t, s, "5 kdump ?", "? 표시는 코드만으로 알 수 없는 기준입니다. m 키로 메모를 적어 주세요.")
}

func TestTUIKoreanKeys(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	typ(u, "ㅁ")
	wants(t, s, "선택 5")
	typ(u, "a")
	wants(t, s, "선택 0")
	typ(u, "ㅡ")
	wants(t, s, "수정 요청 메모")
	key(u, tcell.KeyEscape)
	typ(u, "ㄱ")
	wants(t, s, "결과 파일 경로")
	key(u, tcell.KeyEscape)
	if !typ(u, "ㅂ") {
		t.Fatal("ㅂ 은 종료여야 한다")
	}
}

func TestTUIInputText(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	typ(u, "m")
	if typ(u, "qㅂ가나") {
		t.Fatal("입력 중 q 가 종료됨")
	}
	key(u, tcell.KeyBackspace)
	wants(t, s, "> qㅂ가")
	// 붙여넣기의 줄바꿈은 저장이 아니라 공백이다.
	u.handle(tcell.NewEventPaste(true))
	typ(u, "한글")
	key(u, tcell.KeyEnter)
	typ(u, "둘째")
	u.handle(tcell.NewEventPaste(false))
	u.draw()
	wants(t, s, "> qㅂ가한글 둘째")
	// 가운데 고치기
	key(u, tcell.KeyHome)
	key(u, tcell.KeyDelete)
	key(u, tcell.KeyRight)
	typ(u, "X")
	key(u, tcell.KeyEnter)
	wants(t, s, "메모: ㅂX가한글 둘째")
	// 입력창 밖의 붙여넣기는 키로 처리하지 않는다.
	u.handle(tcell.NewEventPaste(true))
	if typ(u, "aq") {
		t.Fatal("붙여넣기로 종료됨")
	}
	u.handle(tcell.NewEventPaste(false))
	u.draw()
	wants(t, s, "선택 0")
	// 빈 메모는 지운다.
	typ(u, "m")
	for i := 0; i < 20; i++ {
		key(u, tcell.KeyBackspace2)
	}
	key(u, tcell.KeyEnter)
	lacks(t, s, "✎")
	typ(u, "m")
	if !key(u, tcell.KeyCtrlC) {
		t.Fatal("Ctrl+C 는 입력 중에도 종료")
	}
}

func TestTUILongInput(t *testing.T) {
	u, s := newDemoUI(t, 80, 20)
	typ(u, "m")
	typ(u, strings.Repeat("가나다라마바사아자차", 40)+"끝")
	wants(t, s, "끝")
	key(u, tcell.KeyHome)
	wants(t, s, "> 가나다")
}

func TestTUIResult(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	typ(u, "r")
	typ(u, "demo/result.txt")
	key(u, tcell.KeyEnter)
	wants(t, s, "연결 안 됨", "실행 결과", "확인할 곳과 기준", "inactive", "1 selinux OK", "2 chrony FAIL")
	// 결과를 보면서 스크립트를 옮길 수 있다.
	key(u, tcell.KeyDown)
	wants(t, s, "연결 안 됨", "check_chrony.sh")
	key(u, tcell.KeyEscape)
	wants(t, s, "2 chrony FAIL", "요약")
	lacks(t, s, "연결 안 됨")
}

func TestTUIResultErrors(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	write(t, empty, "\n")
	for path, msg := range map[string]string{
		filepath.Join(dir, "none"): "파일 없음: ",
		empty:                      "결과 파일이 비어 있습니다",
		dir:                        "일반 파일이 아닙니다: ",
	} {
		u, s := newDemoUI(t, 120, 36)
		typ(u, "r")
		typ(u, path)
		if key(u, tcell.KeyEnter) {
			t.Fatal("종료됨")
		}
		wants(t, s, msg, "결과 파일 경로")
		lacks(t, s, "selinux OK")
	}
}

func TestTUISearch(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	typ(u, "/")
	typ(u, "없는말")
	key(u, tcell.KeyEnter)
	wants(t, s, "검색 결과 없음", "1 selinux", "5 kdump")
	key(u, tcell.KeyEscape)
	typ(u, "/")
	typ(u, "NOFILE")
	key(u, tcell.KeyEnter)
	wants(t, s, "3 ulimit", "검색 NOFILE", "check_ulimit.sh (읽기 전용)")
	lacks(t, s, "1 selinux")
	key(u, tcell.KeyDown)
	wants(t, s, "check_ulimit.sh (읽기 전용)")
	key(u, tcell.KeyEscape)
	wants(t, s, "1 selinux", "check_ulimit.sh (읽기 전용)")
}

func TestTUIAnalysisCursor(t *testing.T) {
	u, s := newDemoUI(t, 120, 36)
	key(u, tcell.KeyTab)
	key(u, tcell.KeyTab)
	if u.on != 2 {
		t.Fatalf("첫 항목은 2행: %d", u.on)
	}
	for i := 0; i < 20; i++ {
		key(u, tcell.KeyDown)
	}
	if u.on != 7 {
		t.Fatalf("마지막 항목은 7행: %d", u.on)
	}
	// 표시한 줄은 코드 칸에서 강조색이다.
	cells, w, h := s.GetContents()
	n := 0
	for y := 0; y < h; y++ {
		if _, bg, _ := cells[y*w+40].Style.Decompose(); bg == colOn {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("강조 줄 %d개", n)
	}
}

func TestTUILongCode(t *testing.T) {
	src := "#!/bin/bash\n" + strings.Repeat("# 가나다라 long line ", 30) + "\n" + strings.Repeat(":\n", 80) +
		"\tgrep -q x /etc/one || echo \"FAIL one\"\n"
	u, s := simUI(t, []Item{mkItem(1, "check_one.sh", src, nil)}, filepath.Join(t.TempDir(), "s"), 120, 36)
	for _, l := range strings.Split(dump(s), "\n") {
		if strings.Contains(l, "2 # 가나다라") && !strings.Contains(l, "…") {
			t.Fatalf("잘린 줄: %q", l)
		}
	}
	key(u, tcell.KeyTab)
	key(u, tcell.KeyTab)
	wants(t, s, "83     grep -q x")
	for i := 0; i < 9; i++ {
		key(u, tcell.KeyBacktab)
	}
	key(u, tcell.KeyPgDn)
}

func TestTUIScrollPrompt(t *testing.T) {
	var items []Item
	for i := 1; i <= 40; i++ {
		items = append(items, mkItem(i, "check_x"+strings.Repeat("y", i%3)+".sh", "grep -q x /etc/one || echo \"FAIL one\"\n", nil))
		items[i-1].Raw += strings.Repeat("z", i)
	}
	u, s := simUI(t, items, filepath.Join(t.TempDir(), "s"), 80, 20)
	typ(u, "ap")
	lacks(t, s, "40 one | ")
	wants(t, s, "PgDn")
	for i := 0; i < 20; i++ {
		key(u, tcell.KeyPgDn)
	}
	wants(t, s, "40 one | /etc/one")
	for i := 0; i < 20; i++ {
		key(u, tcell.KeyPgUp)
	}
	wants(t, s, "옮겨 적을 프롬프트")
	for i := 0; i < 50; i++ {
		key(u, tcell.KeyDown)
	}
	wants(t, s, "[x] 40 x")
}

func TestTUISizes(t *testing.T) {
	const msg = "창을 80x20 이상으로 키워 주세요"
	u, s := newDemoUI(t, 60, 10)
	wants(t, s, msg)
	s.SetSize(80, 20)
	u.handle(tcell.NewEventResize(80, 20))
	u.draw()
	lacks(t, s, msg)
	wants(t, s, "5 kdump", "SELINUX=disabled", "q 종료")
	s.SetSize(3, 1)
	u.draw()
	if !typ(u, "q") {
		t.Fatal("작은 창에서도 q 는 종료")
	}
}

func TestTUIEmptyList(t *testing.T) {
	u, s := simUI(t, nil, filepath.Join(t.TempDir(), "s"), 120, 36)
	for _, k := range []tcell.Key{tcell.KeyUp, tcell.KeyDown, tcell.KeyTab, tcell.KeyPgDn, tcell.KeyEnter, tcell.KeyEscape} {
		key(u, k)
	}
	typ(u, " ampr/")
	wants(t, s, "run.txt에 스크립트가 없습니다")
	if !typ(u, "q") {
		t.Fatal("q 종료")
	}
}

func TestTUIBadScripts(t *testing.T) {
	bad := mkItem(2, "check_bad.sh", "if [ /etc/bad\n", nil)
	miss := Item{Entry: Entry{No: 1, Raw: "a", Name: "check_a.sh", Err: "파일 없음: /x/check_a.sh"}}
	u, s := simUI(t, []Item{miss, bad}, filepath.Join(t.TempDir(), "s"), 120, 36)
	wants(t, s, "파일 없음: /x/check_a.sh")
	key(u, tcell.KeyTab)
	key(u, tcell.KeyTab)
	key(u, tcell.KeyDown)
	key(u, tcell.KeyTab)
	key(u, tcell.KeyDown)
	wants(t, s, "문법 오류", "/etc/bad")
}

func TestTUIState(t *testing.T) {
	st := filepath.Join(t.TempDir(), "st.json")
	u, _ := simUI(t, demoItems(t), st, 120, 36)
	typ(u, " m")
	typ(u, "기억")
	key(u, tcell.KeyEnter)
	_, s := simUI(t, demoItems(t), st, 120, 36)
	wants(t, s, "[x] 1 selinux ✎", "선택 1", "메모: 기억")

	// 깨진 상태 파일은 덮어쓰지 않는다.
	write(t, st, "{깨짐")
	u, s = simUI(t, demoItems(t), st, 120, 36)
	typ(u, " ")
	wants(t, s, "[x] 1 selinux", "상태 파일 읽기 실패")
	if b, _ := os.ReadFile(st); string(b) != "{깨짐" {
		t.Fatalf("덮어씀: %s", b)
	}

	u, s = simUI(t, demoItems(t), filepath.Join(t.TempDir(), "none", "st.json"), 120, 36)
	typ(u, " ")
	wants(t, s, "[x] 1 selinux", "저장 실패")
}

func TestRunTUI(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	done := make(chan error, 1)
	st := filepath.Join(t.TempDir(), "st.json")
	ready := make(chan bool, 1)
	items := demoItems(t)
	go func() { done <- RunTUI(readyScreen{s, ready}, items, "t", st) }()
	<-ready
	s.InjectKey(tcell.KeyRune, ' ', tcell.ModNone)
	s.InjectKey(tcell.KeyRune, 'q', tcell.ModNone)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("q 로 끝나지 않음")
	}
	if g, _ := LoadState(st); !g.Sel[items[0].Raw] {
		t.Fatal("선택이 저장되지 않음")
	}
}

// readyScreen 은 첫 화면이 그려진 때를 알린다.
type readyScreen struct {
	tcell.SimulationScreen
	ready chan bool
}

func (r readyScreen) Show() {
	r.SimulationScreen.Show()
	select {
	case r.ready <- true:
	default:
	}
}

func TestEUCKRTerminal(t *testing.T) {
	for _, cs := range []string{"eucKR", "euckr", "EUC-KR"} {
		s := tcell.NewSimulationScreen(cs)
		if err := s.Init(); err != nil {
			t.Fatalf("%s: %v", cs, err)
		}
		s.SetContent(0, 0, '가', nil, tcell.StyleDefault)
		s.Show()
		if c, _, _ := s.GetContents(); string(c[0].Bytes) != "\xb0\xa1" {
			t.Fatalf("%s: % x", cs, c[0].Bytes)
		}
		// tcell 은 한 바이트씩 늘려 가며 푼다: 첫 바이트는 버리지 말고 기다려야 한다.
		d, dst := tcell.GetEncoding(cs).NewDecoder(), make([]byte, 12)
		if _, _, err := d.Transform(dst, []byte("\xb0"), true); err != transform.ErrShortSrc {
			t.Fatalf("%s: 반쪽 글자 err=%v", cs, err)
		}
		if n, _, _ := d.Transform(dst, []byte("\xb0\xa1"), true); string(dst[:n]) != "가" {
			t.Fatalf("%s: %q", cs, dst[:n])
		}
		s.Fini()
	}
}
