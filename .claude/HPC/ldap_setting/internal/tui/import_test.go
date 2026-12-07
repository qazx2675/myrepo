package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

// fakeImport 는 노드에 접속하지 않는 표준본 불러오기 훅입니다. Save 는 dir 의 표준본 폴더에 실제로 씁니다.
type fakeImport struct {
	dir   string
	res   ImportResult
	reqs  []ImportRequest
	saved [][]ImportFile
}

func (f *fakeImport) hook() BaseImport {
	return BaseImport{
		Read: func(r ImportRequest) ImportResult {
			f.reqs = append(f.reqs, r)
			return f.res
		},
		Save: func(files []ImportFile) ([]string, error) {
			f.saved = append(f.saved, files)
			for _, fl := range files {
				p := config.BaseFilePath(f.dir, groupOf(fl.Path), fl.Path)
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					return nil, err
				}
				if err := os.WriteFile(p, []byte(fl.Body), 0o600); err != nil {
					return nil, err
				}
			}
			return []string{"base/el8.bak.20260101-000000"}, nil
		},
	}
}

// previewModel 은 저장된 인프라 base 의 미리보기 화면입니다(사이트 a1, a2).
func previewModel(t *testing.T, files map[string]string, mask bool) (*Model, *fakeImport) {
	t.Helper()
	dir := baseDir(t, files)
	m, err := NewPreview(loadText(t, confText()), dir, "base", mask)
	if err != nil {
		t.Fatal(err)
	}
	fi := &fakeImport{dir: dir}
	m.SetImport(fi.hook())
	m.SetSize(120, 80)
	return m, fi
}

// runJob 은 Run 대신 읽기를 실행하고 결과를 화면에 넘깁니다.
func runJob(t *testing.T, m *Model) {
	t.Helper()
	job := m.TakeJob()
	if job == nil {
		t.Fatalf("읽기를 시작하지 않았습니다\n%s", screen(m))
	}
	job()()
}

func TestPreviewArrowAccordion(t *testing.T) {
	m, _ := previewModel(t, nil, false)
	press(m, KeyDown)
	if got := m.SelectedPath(); got != "/etc/autofs.conf" {
		t.Fatalf("아래: %q", got)
	}
	if m.pv.open != "" {
		t.Fatal("접힌 채로 옮기면 펼치지 않아야 합니다")
	}
	press(m, KeyEnter, KeyDown)
	mustShow(t, m, "> [-] /etc/autofs_ldap_auth.conf", "[+] /etc/autofs.conf")
	if strings.Count(screen(m), "[-] ") != 1 {
		t.Errorf("하나만 펼쳐야 합니다\n%s", screen(m))
	}
	press(m, KeyUp)
	mustShow(t, m, "> [-] /etc/autofs.conf", "[+] /etc/autofs_ldap_auth.conf")
	press(m, KeyEnter, KeyDown) // 접은 뒤에는 옮겨도 펼치지 않습니다
	if m.pv.open != "" || m.SelectedPath() != "/etc/autofs_ldap_auth.conf" {
		t.Errorf("open=%q 고른 파일 %q", m.pv.open, m.SelectedPath())
	}
	// Tab 은 예전처럼 커서만 옮기고 펼친 파일은 그대로 둡니다.
	press(m, KeyEnter, KeyTab)
	if m.pv.open != "/etc/autofs_ldap_auth.conf" || m.SelectedPath() != "/etc/resolv.conf" {
		t.Errorf("Tab: open=%q 고른 파일 %q", m.pv.open, m.SelectedPath())
	}
	// 마지막 파일에서 아래, 첫 파일에서 위는 파일을 바꾸지 않습니다.
	press(m, KeyEnd, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown)
	if got := m.SelectedPath(); got != "/etc/ntp.conf" {
		t.Errorf("마지막 파일: %q", got)
	}
}

func TestPreviewPageScrollKeepsCursor(t *testing.T) {
	long := "[domain/default]\n" + strings.Repeat("# 긴 주석 줄\n", 60) + "ldap_uri = {uri1}\n"
	m, _ := previewModel(t, map[string]string{"el8/etc/sssd/sssd.conf": long}, false)
	m.SetSize(80, 24)
	press(m, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown, KeyEnter) // sssd.conf 펼침
	if m.SelectedPath() != "/etc/sssd/sssd.conf" {
		t.Fatalf("고른 파일 %q", m.SelectedPath())
	}
	mustShow(t, m, "> [-] /etc/sssd/sssd.conf") // 펼친 파일 줄이 화면에 있어야 합니다
	top := m.scroll
	press(m, KeyPgDn)
	m.View()
	if m.scroll <= top || m.SelectedPath() != "/etc/sssd/sssd.conf" {
		t.Errorf("PgDn: scroll %d -> %d, 고른 파일 %q", top, m.scroll, m.SelectedPath())
	}
	press(m, KeyEnd)
	mustShow(t, m, "ldap_uri = ")
	press(m, KeyHome)
	m.View()
	if m.scroll != 0 {
		t.Errorf("Home: scroll %d", m.scroll)
	}
	press(m, KeyDown) // 옮기면 펼친 파일 줄과 내용이 보이게 맞춥니다
	mustShow(t, m, "> [-] /etc/chrony.conf")
}

func TestImportOneCommonFile(t *testing.T) {
	m, fi := previewModel(t, nil, false)
	mustShow(t, m, "i 이 파일 불러오기", "I 모두 불러오기")
	fi.res = ImportResult{Files: []ImportFile{{Group: "common", Path: "/etc/openldap/ldap.conf", Host: "n7", Status: "OK", Body: "URI {uri1} {uri2} {uri3}\n"}}}
	typ(m, "i") // 첫 파일(공통)
	mustShow(t, m, "> RHEL 8·9 노드에서", "RHEL 6·7 노드에서")
	press(m, KeyDown, KeyEnter)
	mustShow(t, m, "RHEL 6·7 노드:")
	if strings.Contains(screen(m), "RHEL 8·9 노드:") {
		t.Errorf("공통 파일 하나는 고른 노드만 묻습니다\n%s", screen(m))
	}
	typ(m, "n7")
	press(m, KeyEnter)
	mustShow(t, m, "불러오는 중 (n7)...")
	if len(fi.reqs) != 0 {
		t.Fatal("Update 안에서 노드를 읽으면 화면이 멈춥니다")
	}
	runJob(t, m)
	if len(fi.reqs) != 1 || fi.reqs[0] != (ImportRequest{EL7: "n7", Path: "/etc/openldap/ldap.conf"}) {
		t.Fatalf("요청 %+v", fi.reqs)
	}
	// 표준본이 없던 파일은 묻지 않고 저장하고, 미리보기를 새 표준본으로 다시 만듭니다.
	if len(fi.saved) != 1 || len(fi.saved[0]) != 1 {
		t.Fatalf("저장 %+v", fi.saved)
	}
	mustShow(t, m, "표준본을 저장했습니다: /etc/openldap/ldap.conf", "[+] /etc/openldap/ldap.conf (표준본(참고용))")
}

func TestImportChangedAsksWithPlainWords(t *testing.T) {
	old := "[domain/default]\nldap_uri = {uri1}\nold_only = 1\n"
	m, fi := previewModel(t, map[string]string{"el8/etc/sssd/sssd.conf": old}, false)
	press(m, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown)
	fi.res = ImportResult{Files: []ImportFile{{Group: "el8", Path: "/etc/sssd/sssd.conf", Host: "n8", Status: "OK",
		Body: "[domain/default]\nldap_uri = {uri1} {uri2}\nnew_only = 2\ncache_credentials = True\n"}}}
	typ(m, "i")
	mustShow(t, m, "RHEL 8·9 노드:")
	typ(m, "n8")
	press(m, KeyEnter)
	runJob(t, m)
	mustShow(t, m, "기존 표준본과 다른 파일이 있습니다",
		"바뀐 줄 예전: ldap_uri = {uri1} → 새: ldap_uri = {uri1} {uri2}",
		"바뀐 줄 예전: old_only = 1 → 새: new_only = 2",
		"새로 생긴 줄: cache_credentials = True", "y = 저장")
	for _, l := range m.View().Lines {
		if strings.HasPrefix(l.Text, "+ ") || strings.HasPrefix(l.Text, "- ") || strings.HasPrefix(strings.TrimSpace(l.Text), "+ ") {
			t.Errorf("+/- 기호로 보이면 안 됩니다: %q", l.Text)
		}
		if strings.Contains(l.Text, "예전: ldap_uri") && (len(l.Spans) != 2 || l.Spans[0].Style != Del || l.Spans[1].Style != Add) {
			t.Errorf("예전은 빨간색, 새것은 초록색이어야 합니다: %+v", l)
		}
	}
	if len(fi.saved) != 0 {
		t.Fatal("확인하기 전에 저장했습니다")
	}
	typ(m, "y")
	if len(fi.saved) != 1 {
		t.Fatalf("y 인데 저장하지 않았습니다: %+v", fi.saved)
	}
	mustShow(t, m, "표준본을 저장했습니다: /etc/sssd/sssd.conf", "base/el8.bak.20260101-000000")
	press(m, KeyEnter)
	mustShow(t, m, "cache_credentials = True")
}

func TestImportNoChangeAndRefuse(t *testing.T) {
	body := "[domain/default]\nldap_uri = {uri1}\n"
	m, fi := previewModel(t, map[string]string{"el8/etc/sssd/sssd.conf": body}, false)
	press(m, KeyDown, KeyDown, KeyDown, KeyDown, KeyDown)
	ask := func(r ImportResult) {
		fi.res = r
		typ(m, "i")
		typ(m, "n8")
		press(m, KeyEnter)
		runJob(t, m)
	}
	ask(ImportResult{Files: []ImportFile{{Group: "el8", Path: "/etc/sssd/sssd.conf", Host: "n8", Status: "OK", Body: body}}})
	mustShow(t, m, "바뀐 내용 없음(저장 안 함): /etc/sssd/sssd.conf")
	// 바뀐 파일을 n 으로 거절하면 저장하지 않습니다.
	ask(ImportResult{Files: []ImportFile{{Group: "el8", Path: "/etc/sssd/sssd.conf", Host: "n8", Status: "OK", Body: body + "x = 1\n"}}})
	typ(m, "n")
	mustShow(t, m, "바뀐 내용을 저장하지 않음")
	// 노드 OS 가 맞지 않는 등 읽기에 실패하면 오류만 보이고 저장하지 않습니다.
	ask(ImportResult{Err: "RHEL 8·9 노드 n8: RHEL 8·9 노드가 아닙니다"})
	mustShow(t, m, "[오류] 표준본을 불러오지 못했습니다: RHEL 8·9 노드 n8: RHEL 8·9 노드가 아닙니다")
	if len(fi.saved) != 0 {
		t.Errorf("저장하면 안 됩니다: %+v", fi.saved)
	}
}

func TestImportAllAsksBothNodes(t *testing.T) {
	m, fi := previewModel(t, nil, false)
	typ(m, "I")
	mustShow(t, m, "표준본 불러오기: 9개 모두", "RHEL 8·9 노드:")
	press(m, KeyEnter) // RHEL 8·9 건너뜀
	mustShow(t, m, "RHEL 8·9 노드: (건너뜀)", "RHEL 6·7 노드:")
	press(m, KeyEnter) // 둘 다 비우면 취소
	mustShow(t, m, "노드를 모두 비워 불러오기를 취소했습니다")
	if m.TakeJob() != nil || len(fi.reqs) != 0 {
		t.Fatal("둘 다 비웠는데 읽으려 합니다")
	}
	typ(m, "I")
	typ(m, "n8")
	press(m, KeyEnter)
	typ(m, "n8")
	press(m, KeyEnter)
	mustShow(t, m, "같은 노드를 줄 수 없습니다")
	press(m, KeyBackspace, KeyBackspace)
	typ(m, "bad name")
	mustShow(t, m, "영문, 숫자, . _ - 만")
	typ(m, "n7")
	press(m, KeyEnter)
	mustShow(t, m, "불러오는 중 (n8, n7)...")
	press(m, KeyEsc) // 그만두면 늦게 온 결과는 버립니다
	job := m.TakeJob()
	job()()
	if len(fi.saved) != 0 || m.imp.mode != impNone {
		t.Errorf("그만둔 읽기의 결과를 썼습니다: %+v", fi.saved)
	}
	if fi.reqs[0] != (ImportRequest{EL8: "n8", EL7: "n7"}) {
		t.Errorf("요청 %+v", fi.reqs[0])
	}
}

func TestImportHiddenWhenMasked(t *testing.T) {
	m, fi := previewModel(t, nil, true)
	if s := screen(m); strings.Contains(s, "불러오기") && strings.Contains(s, "i 이 파일") {
		t.Errorf("-mask-secret 에서는 i/I 를 안내하지 않습니다\n%s", s)
	}
	typ(m, "i")
	typ(m, "I")
	if m.imp.mode != impNone || m.TakeJob() != nil || len(fi.reqs) != 0 {
		t.Error("-mask-secret 에서는 i/I 가 동작하지 않아야 합니다")
	}
	// 수동 입력 최종 확인에서도 같습니다.
	r := toReview(t)
	r.SetPreview("", true)
	r.SetImport(fi.hook())
	if strings.Contains(screen(r), "i 이 파일 불러오기") {
		t.Error("최종 확인에서도 가림 모드면 i 를 안내하지 않습니다")
	}
}

func TestImportFromReview(t *testing.T) {
	m := toReview(t)
	fi := &fakeImport{dir: t.TempDir()}
	m.SetPreview(fi.dir, false)
	m.SetImport(fi.hook())
	mustShow(t, m, "i 이 파일 불러오기", "y 저장")
	typ(m, "I")
	mustShow(t, m, "RHEL 8·9 노드:")
	press(m, KeyEsc)
	if m.step != stepReview || m.imp.mode != impNone {
		t.Errorf("Esc 는 불러오기만 취소해야 합니다: step=%d", m.step)
	}
	mustShow(t, m, "불러오기를 취소했습니다")
}

func TestLineChanges(t *testing.T) {
	got := lineChanges([]string{"a", "b = 1", "c", "gone"}, []string{"a", "b = 2", "c", "new1", "new2"})
	want := []lineChange{{'c', "b = 1", "b = 2"}, {'c', "gone", "new1"}, {'+', "", "new2"}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, 기대 %+v", i, got[i], want[i])
		}
	}
	lines := changeLines([]lineChange{{'-', "x", ""}, {'c', strings.Repeat("o", 50), strings.Repeat("n", 50)}}, 80)
	if lines[0].Text != "  없어진 줄: x" || lines[0].Style != Del {
		t.Errorf("%+v", lines[0])
	}
	if len(lines) != 3 || !strings.Contains(lines[1].Text, "예전: ") || !strings.Contains(lines[2].Text, "→  새: ") {
		t.Errorf("긴 바뀐 줄은 두 줄로 나눕니다: %+v", lines)
	}
}

func TestPainterDiff(t *testing.T) {
	f := Frame{Lines: []Line{{Text: "a"}, {Text: "b"}, {Text: strings.Repeat("x", 10)}}}
	var p painter
	first := p.paint(f, 4, 10, false)
	for _, want := range []string{syncStart, "\x1b[1;1Ha\x1b[K", "\x1b[2;1Hb\x1b[K", "\x1b[4;1H\x1b[2K", "\x1b[?25l", syncEnd} {
		if !strings.Contains(first, want) {
			t.Errorf("처음에는 모든 줄을 씁니다: %q 없음\n%q", want, first)
		}
	}
	if strings.Contains(first, "\x1b[3;1H"+strings.Repeat("x", 10)+"\x1b[K") {
		t.Error("폭을 다 채운 줄 뒤에는 줄 끝 지우기를 쓰지 않습니다")
	}
	if s := p.paint(f, 4, 10, false); s != "" {
		t.Errorf("바뀐 것이 없으면 쓰지 않습니다: %q", s)
	}
	f.Lines[1].Text = "B"
	s := p.paint(f, 4, 10, false)
	if !strings.Contains(s, "\x1b[2;1HB\x1b[K") || strings.Contains(s, "\x1b[1;1H") || strings.Contains(s, "\x1b[2J") || strings.Contains(s, "?25") {
		t.Errorf("바뀐 줄만 씁니다: %q", s)
	}
	f.Row, f.Col = 2, 3
	if s := p.paint(f, 4, 10, false); s != syncStart+"\x1b[2;3H\x1b[?25h"+syncEnd {
		t.Errorf("커서만 보이게: %q", s)
	}
	if s := p.paint(f, 4, 10, false); s != "" {
		t.Errorf("커서를 다시 보이게 하지 않습니다: %q", s)
	}
	p.redraw()
	if s := p.paint(f, 4, 10, false); !strings.Contains(s, "\x1b[2J") || !strings.Contains(s, "\x1b[1;1Ha") {
		t.Errorf("Ctrl+L 은 지우고 모두 씁니다: %q", s)
	}
	if s := p.paint(f, 5, 10, false); !strings.Contains(s, "\x1b[1;1Ha") || strings.Contains(s, "\x1b[2J") {
		t.Errorf("크기가 바뀌면 모두 씁니다(화면 지우기 없이): %q", s)
	}
}

func TestReviewLinesCached(t *testing.T) {
	m := toReview(t)
	calls := 0
	m.pv.fn = func(cfg *config.Config, name, site string, b *config.Base, mask bool) ([]render.PreviewFile, error) {
		calls++
		return render.Preview(cfg, name, site, b, mask)
	}
	a := m.reviewLines()
	m.View()
	b := m.reviewLines()
	if &a[0] != &b[0] {
		t.Error("같은 입력이면 만든 줄을 다시 써야 합니다")
	}
	press(m, KeyDown) // 커서가 바뀌면 다시 만듭니다(Preview 는 부르지 않음)
	if c := m.reviewLines(); &c[0] == &a[0] || m.pv.selRow == 0 {
		t.Error("커서가 바뀌었는데 예전 줄을 씁니다")
	}
	m.pv.reset()
	m.reviewLines()
	if calls != 2 {
		t.Errorf("Preview 호출 %d (처음 1, 화면 진입 1)", calls)
	}
	// 1단계 목록은 인프라 목록이 바뀔 때만 다시 만듭니다.
	s1 := m.startItems()
	if s2 := m.startItems(); &s1[0] != &s2[0] {
		t.Error("1단계 목록을 매번 만듭니다")
	}
	m.refresh(m.cfg)
	if s3 := m.startItems(); &s1[0] == &s3[0] {
		t.Error("설정이 바뀌었는데 1단계 목록이 그대로입니다")
	}
}

func TestEditCopyScannedOnce(t *testing.T) {
	m, _ := previewModel(t, nil, false)
	m.SetTemplateEdit(TemplateEdit{ConfigPath: filepath.Join(m.pv.confDir, "ldap_config.conf")})
	m.View()
	if err := writeEditCopy(m.editFile("/etc/resolv.conf"), "x\n"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(screen(m), "편집 중인 사본 있음") {
		t.Error("그릴 때마다 편집본 폴더를 읽으면 안 됩니다")
	}
	m.editCopiesChanged() // 편집기 종료, 저장, 화면 진입 때
	mustShow(t, m, "/etc/resolv.conf (표준본 없음 - 불러오기 필요) (편집 중인 사본 있음)")
}

func TestEscWaitFrom(t *testing.T) {
	for s, want := range map[string]int{"": 40, "abc": 40, "10": 40, "120": 120, "5000": 40} {
		if got := int(escWaitFrom(s).Milliseconds()); got != want {
			t.Errorf("%q: %dms, 기대 %dms", s, got, want)
		}
	}
}
