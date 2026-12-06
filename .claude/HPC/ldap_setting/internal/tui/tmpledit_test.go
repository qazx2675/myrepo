package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

// editEnv 는 설정 파일과 폴더를 실제로 만들어 두고, 편집기를 시험용 함수로 바꿔 끼운 화면입니다.
type editEnv struct {
	t     *testing.T
	dir   string
	conf  string
	m     *Model
	calls []string // 편집기가 열었을 때 본 편집본 내용
	edit  func(cur string) string
}

const (
	n2Conf = "infra.n2.uri1 = ldap://10.8.0.1/\n" +
		"infra.n2.uri2 = ldap://10.8.0.2/\n" +
		"infra.n2.uri3 = NONE\n" +
		"infra.n2.binddn = uid=svc2," + suffix + "\n" +
		"infra.n2.bindpw = TEST_n2\n" +
		"infra.n2.dns = 10.8.1.1\n" +
		"infra.n2.ntp = 10.8.2.1\n" +
		"infra.n2.default_site = a1\n" +
		"infra.n2.site.a1.uri_order = uri1,uri2\n" +
		"infra.n2.site.a1.storage = s2\n" +
		"infra.n2.site.a1.mountpoint = /appl8\n"
	ntpOld = "# 옛 양식\nserver {ntp1} iburst\n"
)

// newEditEnv 는 인프라 base, n2 가 있는 설정 파일(extra 는 그 뒤에 붙임)로 base 의 미리보기 화면을 만듭니다.
func newEditEnv(t *testing.T, extra string) *editEnv {
	t.Helper()
	e := &editEnv{t: t, dir: t.TempDir()}
	e.conf = filepath.Join(e.dir, "ldap_config.conf")
	if err := os.WriteFile(e.conf, []byte(confText()+n2Conf+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(e.conf)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewPreview(cfg, e.dir, "base", false)
	if err != nil {
		t.Fatal(err)
	}
	m.SetSize(120, 40)
	m.SetTemplateEdit(TemplateEdit{ConfigPath: e.conf, Editor: e.editor,
		Now: func() time.Time { return time.Date(2026, 12, 7, 9, 8, 7, 0, time.UTC) }})
	e.m = m
	return e
}

func (e *editEnv) editor(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	e.calls = append(e.calls, string(b))
	if e.edit == nil {
		return nil
	}
	return os.WriteFile(file, []byte(e.edit(string(b))), 0o600)
}

func (e *editEnv) confData() string {
	b, err := os.ReadFile(e.conf)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func (e *editEnv) baks() []string {
	g, _ := filepath.Glob(e.conf + ".bak.*")
	return g
}

// selectFile 은 목록에서 path 를 고릅니다.
func (e *editEnv) selectFile(path string) {
	e.t.Helper()
	for i := 0; i < 12 && e.m.SelectedPath() != path; i++ {
		press(e.m, KeyTab)
	}
	if e.m.SelectedPath() != path {
		e.t.Fatalf("%s 를 고르지 못했습니다", path)
	}
}

// pressE 는 e 를 눌러 편집기를 한 번 돌립니다(ActEdit 이면 RunEditor 를 부릅니다).
func (e *editEnv) pressE() Action {
	e.t.Helper()
	a := typ(e.m, "e")
	if a == ActEdit {
		e.m.RunEditor()
	}
	return a
}

func TestEditSaveNewCommon(t *testing.T) {
	e := newEditEnv(t, "")
	old := e.confData()
	e.edit = func(cur string) string { return cur + "# 추가\n" }
	e.selectFile("/etc/autofs.conf")
	mustShow(t, e.m, "e 양식 편집")
	if a := e.pressE(); a != ActEdit {
		t.Fatalf("e 는 ActEdit: %d", a)
	}
	// 공통 양식도 표준본도 없으면 도구가 바꾸는 줄을 변수 형태로 시작합니다.
	if len(e.calls) != 1 || e.calls[0] != "ldap_uri = \"{uri1} {uri2} {uri3}\"\n" {
		t.Fatalf("편집 시작 내용 %q", e.calls)
	}
	file := filepath.Join(e.dir, "work", "template_edit", "_etc_autofs.conf.edit")
	st, err := os.Stat(file)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("편집본 %v %v", err, st)
	}
	if st, _ := os.Stat(filepath.Dir(file)); st.Mode().Perm() != 0o700 {
		t.Errorf("편집본 폴더 권한 %v", st.Mode().Perm())
	}
	mustShow(t, e.m, "공통 양식 편집: /etc/autofs.conf", "이 양식은 인프라 2개 모두에 적용됩니다 (전용 양식이 있는 인프라 제외: 없음)",
		"설정 파일", "공통 양식이 바뀝니다", "표준본도 없어", "+ # 추가", "y 저장", "e 다시 편집", "r 원래대로", "Esc 나중에")
	for _, l := range e.m.View().Lines {
		if l.Text == "+ # 추가" && l.Style != Add {
			t.Errorf("추가된 줄은 Add 스타일: %v", l.Style)
		}
	}
	checkBounds(t, e.m, e.m.View())
	if e.confData() != old {
		t.Error("저장 전에 설정 파일이 바뀌었습니다")
	}

	typ(e.m, "y")
	want := old + "\n@template /etc/autofs.conf\nldap_uri = \"{uri1} {uri2} {uri3}\"\n# 추가\n@end\n"
	if !strings.HasSuffix(old, "\n") {
		t.Fatal("시험 설정은 줄바꿈으로 끝나야 합니다")
	}
	if got := e.confData(); got != want {
		t.Errorf("설정 파일\n%s", got)
	}
	if b := e.baks(); len(b) != 1 || b[0] != e.conf+".bak.20261207-090807" {
		t.Errorf("백업 %v", b)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("저장하면 편집본을 지워야 합니다")
	}
	// 설정을 다시 읽고 미리보기를 새로 만듭니다.
	if _, ok := e.m.cfg.CommonTemplate("/etc/autofs.conf"); !ok {
		t.Error("설정을 다시 읽지 않았습니다")
	}
	mustShow(t, e.m, "[+] /etc/autofs.conf (공통 양식)", "공통 양식을 저장했습니다")
	press(e.m, KeyEnter)
	mustShow(t, e.m, "# 추가")
	if strings.Contains(screen(e.m), "편집 중인 사본") {
		t.Error("저장한 파일에 편집 중 표시가 남았습니다")
	}
}

func TestEditExistingCommonKeepsRest(t *testing.T) {
	extra := "@template /etc/ntp.conf\n" + ntpOld + "@end\n# 맨 끝 주석\n"
	e := newEditEnv(t, extra)
	old := e.confData()
	e.edit = func(cur string) string { return strings.Replace(cur, "iburst", "iburst minpoll 4", 1) }
	e.selectFile("/etc/ntp.conf")
	e.pressE()
	if e.calls[0] != ntpOld {
		t.Fatalf("공통 양식으로 시작해야 합니다: %q", e.calls[0])
	}
	mustShow(t, e.m, "- server {ntp1} iburst", "+ server {ntp1} iburst minpoll 4")
	if strings.Contains(screen(e.m), "# 옛 양식") {
		t.Error("바뀌지 않은 줄은 diff 에 나오면 안 됩니다")
	}
	typ(e.m, "y")
	want := strings.Replace(old, ntpOld, "# 옛 양식\nserver {ntp1} iburst minpoll 4\n", 1)
	if got := e.confData(); got != want {
		t.Errorf("공통 양식 본문만 바뀌어야 합니다\n%s", got)
	}
	if b := e.baks(); len(b) != 1 {
		t.Fatalf("백업 %v", b)
	} else if data, _ := os.ReadFile(b[0]); string(data) != old {
		t.Error("백업이 원본과 다릅니다")
	}
	if st, _ := os.Stat(e.conf); st.Mode().Perm() != 0o600 {
		t.Errorf("권한 %v", st.Mode().Perm())
	}
}

func TestEditSeedFromBase(t *testing.T) {
	e := newEditEnv(t, "")
	f := filepath.Join(e.dir, "base", "el8", "etc", "sssd", "sssd.conf")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(ssdBase), 0o600); err != nil {
		t.Fatal(err)
	}
	e.m.pv.reset()
	e.selectFile("/etc/sssd/sssd.conf")
	e.pressE()
	if e.calls[0] != ssdBase {
		t.Errorf("표준본 내용(변수 그대로)으로 시작해야 합니다: %q", e.calls[0])
	}
	mustShow(t, e.m, "바뀐 내용 없음")
	if _, err := os.Stat(filepath.Join(e.dir, "work", "template_edit", "_etc_sssd_sssd.conf.edit")); err == nil {
		t.Error("바뀐 내용이 없으면 편집본을 남기지 않습니다")
	}
	if len(e.baks()) != 0 {
		t.Error("바뀐 내용이 없으면 저장하지 않습니다")
	}
}

func TestEditReeditThenSave(t *testing.T) {
	e := newEditEnv(t, "")
	n := 0
	e.edit = func(cur string) string {
		n++
		return cur + "# 편집 " + string(rune('0'+n)) + "\n"
	}
	e.selectFile("/etc/resolv.conf")
	e.pressE()
	mustShow(t, e.m, "+ # 편집 1")
	if a := typ(e.m, "e"); a != ActEdit {
		t.Fatalf("다시 편집은 ActEdit: %d", a)
	}
	e.m.RunEditor()
	if !strings.Contains(e.calls[1], "# 편집 1") {
		t.Errorf("다시 편집은 편집본에서 이어집니다: %q", e.calls[1])
	}
	mustShow(t, e.m, "+ # 편집 1", "+ # 편집 2")
	typ(e.m, "y")
	if got := e.confData(); !strings.Contains(got, "# 편집 1\n# 편집 2\n@end") {
		t.Errorf("두 번 고친 내용이 저장돼야 합니다\n%s", got)
	}
}

func TestEditRevertAndLater(t *testing.T) {
	e := newEditEnv(t, "")
	old := e.confData()
	e.edit = func(cur string) string { return cur + "# 메모\n" }
	file := filepath.Join(e.dir, "work", "template_edit", "_etc_resolv.conf.edit")

	e.selectFile("/etc/resolv.conf")
	e.pressE()
	typ(e.m, "r")
	if _, err := os.Stat(file); err == nil {
		t.Error("원래대로 하면 편집본을 지웁니다")
	}
	if e.confData() != old || len(e.baks()) != 0 {
		t.Error("원래대로는 설정 파일을 건드리지 않습니다")
	}
	mustShow(t, e.m, "[설정 파일 미리보기]", "편집본을 지우고")

	e.pressE()
	if a := press(e.m, KeyEsc); a != ActNone {
		t.Fatalf("Esc 는 나중에 하기입니다(나가지 않음): %d", a)
	}
	mustShow(t, e.m, "[설정 파일 미리보기]", "편집본을 남겨 두었습니다", "[+] /etc/resolv.conf (표준본 없음 - 불러오기 필요) (편집 중인 사본 있음)")
	if _, err := os.Stat(file); err != nil {
		t.Error("나중에 는 편집본을 남깁니다")
	}
	if e.confData() != old {
		t.Error("나중에 는 설정 파일을 건드리지 않습니다")
	}
}

func TestEditResumeAfterRestart(t *testing.T) {
	e := newEditEnv(t, "")
	e.edit = func(cur string) string { return cur + "# 남긴 메모\n" }
	e.selectFile("/etc/resolv.conf")
	e.pressE()
	press(e.m, KeyEsc)

	// 다시 실행한 것처럼 새 화면을 만듭니다.
	cfg, err := config.Load(e.conf)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := NewPreview(cfg, e.dir, "base", false)
	m.SetSize(120, 40)
	m.SetTemplateEdit(TemplateEdit{ConfigPath: e.conf, Editor: e.editor})
	e.m, e.calls, e.edit = m, nil, nil
	mustShow(t, m, "(편집 중인 사본 있음)")
	e.selectFile("/etc/resolv.conf")
	if a := typ(m, "e"); a != ActNone {
		t.Fatalf("남은 편집본이 있으면 먼저 묻습니다: %d", a)
	}
	mustShow(t, m, "이전 편집본이 남아 있습니다. 이어서 편집할까요? [y 이어서 / n 버리고 새로]")
	checkBounds(t, m, m.View())
	if typ(m, "y") != ActEdit {
		t.Fatal("y 는 편집기를 띄웁니다")
	}
	m.RunEditor()
	if !strings.Contains(e.calls[0], "# 남긴 메모") {
		t.Errorf("이어서 편집하면 남은 편집본이 열립니다: %q", e.calls[0])
	}
	mustShow(t, m, "+ # 남긴 메모")
	press(m, KeyEsc)

	typ(m, "e")
	if typ(m, "n") != ActEdit {
		t.Fatal("n 은 새 편집본으로 편집기를 띄웁니다")
	}
	m.RunEditor()
	if strings.Contains(e.calls[1], "# 남긴 메모") {
		t.Errorf("버리고 새로 시작해야 합니다: %q", e.calls[1])
	}
}

func TestEditCheckErrorShowsLine(t *testing.T) {
	e := newEditEnv(t, "")
	old := e.confData()
	e.edit = func(cur string) string { return "# 주석\nserver {ntp9}\nuri {uri1}\nbindpw {bindpw}\n" }
	e.selectFile("/etc/nslcd.conf")
	e.pressE()
	mustShow(t, e.m, "2번째 줄: 모르는 변수입니다: {ntp9}", "e 다시 편집", "r 원래대로", "Esc 나중에")
	if s := screen(e.m); strings.Contains(s, "y 저장") {
		t.Errorf("오류가 있으면 저장 키가 없어야 합니다\n%s", s)
	}
	typ(e.m, "y")
	if e.confData() != old || len(e.baks()) != 0 {
		t.Error("오류가 있으면 저장하면 안 됩니다")
	}
	mustShow(t, e.m, "e(다시 편집)")
	e.edit = func(cur string) string { return "uri {uri1}\nbindpw {bindpw}\n" }
	if typ(e.m, "e") != ActEdit {
		t.Fatal("e 로 다시 편집")
	}
	e.m.RunEditor()
	mustShow(t, e.m, "y 저장", "+ uri {uri1}")
	typ(e.m, "y")
	if !strings.Contains(e.confData(), "@template /etc/nslcd.conf\nuri {uri1}\nbindpw {bindpw}\n@end\n") {
		t.Errorf("고친 뒤 저장\n%s", e.confData())
	}

	// {bindpw} 자리 규칙
	e.edit = func(cur string) string { return "uri {bindpw}\n" }
	e.selectFile("/etc/ntp.conf")
	e.pressE()
	mustShow(t, e.m, "1번째 줄: {bindpw} 는")
	press(e.m, KeyEsc)
}

func TestEditEditorFailure(t *testing.T) {
	e := newEditEnv(t, "")
	m := e.m
	m.ed.Editor = func(string) error { return os.ErrNotExist }
	e.selectFile("/etc/ntp.conf")
	typ(m, "e")
	m.RunEditor()
	mustShow(t, m, "편집기를 실행하지 못했습니다", "e 다시 편집")
	press(m, KeyEsc)
}

func TestEditDedicatedWarning(t *testing.T) {
	e := newEditEnv(t, "@template /etc/chrony.conf infra=base\nserver {ntp1}\n@end\n")
	e.edit = func(cur string) string { return cur + "# 공통\n" }
	e.selectFile("/etc/chrony.conf")
	mustShow(t, e.m, "(인프라 전용 양식)")
	if a := typ(e.m, "e"); a != ActNone {
		t.Fatalf("전용 양식이 있으면 먼저 묻습니다: %d", a)
	}
	mustShow(t, e.m, "이 인프라는 전용 양식이 우선합니다. 공통 양식을 고쳐도 이 인프라에는 반영되지 않습니다",
		"전용 양식이 있는 인프라 제외: base", "y 계속", "n 취소")
	typ(e.m, "n")
	if len(e.calls) != 0 || e.m.ed.mode != edNone {
		t.Error("n 은 취소입니다")
	}
	typ(e.m, "e")
	if typ(e.m, "y") != ActEdit {
		t.Fatal("y 는 계속")
	}
	e.m.RunEditor()
	// 전용 양식이 있는 인프라는 공통 양식이 없을 때도 전용 양식 본문으로 시작하지 않고, 공통 양식(없음)에서 시작합니다.
	if e.calls[0] == "server {ntp1}\n" {
		t.Errorf("전용 양식 본문이 아니라 공통 양식에서 시작해야 합니다: %q", e.calls[0])
	}
	mustShow(t, e.m, "이 인프라는 전용 양식이 우선하므로")
	typ(e.m, "y")
	if !strings.Contains(e.confData(), "@template /etc/chrony.conf\n") || !strings.Contains(e.confData(), "@template /etc/chrony.conf infra=base\nserver {ntp1}\n@end\n") {
		t.Errorf("전용 양식은 그대로, 공통 양식이 추가돼야 합니다\n%s", e.confData())
	}
}

func TestEditCCCAutoApplSkipped(t *testing.T) {
	cfg := loadText(t, confText())
	m := NewKind(cfg, "", KindCCC)
	put(m, "ccc1", "10.3.0.1", "10.3.0.2", "", "ccc{N}_search", "21_Ccc{N}")
	put(m, "10.3.1.1", "10.3.1.2", "", "", "", "")
	press(m, KeyEnter)
	put(m, "uri1,uri2,uri3", "uri2,uri1,uri3", "uri1,uri2,uri3", "uri2,uri1,uri3")
	m.SetSize(120, 80)
	m.SetTemplateEdit(TemplateEdit{ConfigPath: filepath.Join(t.TempDir(), "c.conf"), Editor: func(string) error { t.Fatal("편집기를 부르면 안 됩니다"); return nil }})
	press(m, KeyTab, KeyTab, KeyTab, KeyTab)
	if m.SelectedPath() != "/etc/auto.appl" {
		t.Fatalf("선택 %s", m.SelectedPath())
	}
	if a := typ(m, "e"); a != ActNone {
		t.Fatalf("CCC 의 auto.appl 은 편집하지 않습니다: %d", a)
	}
	mustShow(t, m, "CCC 는 /etc/auto.appl 를 쓰지 않으므로")
}

func TestEditInReviewAndOnce(t *testing.T) {
	for _, once := range []bool{false, true} {
		dir := t.TempDir()
		conf := filepath.Join(dir, "ldap_config.conf")
		if err := os.WriteFile(conf, []byte(confText()), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(conf)
		if err != nil {
			t.Fatal(err)
		}
		var m *Model
		if once {
			m = NewKind(cfg, "", KindOnce)
			put(m, "10.0.0.11", "10.0.0.12", "", "oncesvc", testPW)
			put(m, "10.0.1.1", "10.0.1.2", "", "", "", "")
			put(m, "stor-once", "/appl_once", "")
		} else {
			m = New(cfg, "")
			m.choice = 0
			press(m, KeyEnter)
			fillDirect(m)
			press(m, KeyDown, KeyEnter)
		}
		if m.step != stepReview {
			t.Fatalf("단계 %d\n%s", m.step, screen(m))
		}
		m.SetSize(120, 80)
		m.SetPreview(dir, false)
		m.SetTemplateEdit(TemplateEdit{ConfigPath: conf, Editor: func(file string) error {
			b, _ := os.ReadFile(file)
			return os.WriteFile(file, append(b, "# 최종 확인에서\n"...), 0o600)
		}})
		mustShow(t, m, "e 양식 편집", "y ")
		for m.SelectedPath() != "/etc/autofs.conf" {
			press(m, KeyTab)
		}
		if typ(m, "e") != ActEdit {
			t.Fatal("e 는 최종 확인에서도 편집기를 띄웁니다")
		}
		m.RunEditor()
		mustShow(t, m, "인프라 ", "모두에 적용됩니다")
		if once {
			mustShow(t, m, "이번만 사용(일회성) 중이어도 저장하면 설정 파일의 공통 양식이 바뀝니다")
		} else if strings.Contains(screen(m), "일회성") {
			t.Error("일회성 문구는 이번만 사용 흐름에만 나옵니다")
		}
		typ(m, "y")
		got, _ := os.ReadFile(conf)
		if !strings.Contains(string(got), "# 최종 확인에서\n@end\n") {
			t.Errorf("공통 양식 저장 once=%v\n%s", once, got)
		}
		// 저장한 뒤에도 입력한 값으로 저장할 수 있어야 합니다(양식을 다시 읽어 초안과 같게 맞춥니다).
		if m.step != stepReview {
			t.Errorf("저장 뒤 단계 %d", m.step)
		}
		if err := m.Draft(m.previewName()).Check(m.cfg); !once && err != nil && !strings.Contains(err.Error(), "이름") {
			t.Errorf("저장한 뒤의 초안 검사: %v", err)
		}
		if _, ok := m.Draft("x1").Infra.Templates["/etc/autofs.conf"]; !ok {
			t.Error("초안이 새 공통 양식을 따라야 합니다")
		}
	}
}

func TestEditScopeCount(t *testing.T) {
	e := newEditEnv(t, "@template /etc/ntp.conf infra=n2\nserver {ntp1}\n@end\n")
	e.m.ed.path = "/etc/ntp.conf"
	n, excl := e.m.applyScope()
	if n != 1 || strings.Join(excl, ",") != "n2" {
		t.Errorf("적용 인프라 %d, 제외 %v", n, excl)
	}
	if w := e.m.scopeWarning(); !strings.Contains(w, "인프라 1개 모두에 적용됩니다 (전용 양식이 있는 인프라 제외: n2)") {
		t.Error(w)
	}
}

func TestEditScopeAutoApplExcludesCCC(t *testing.T) {
	e := newEditEnv(t, "")
	in := e.m.cfg.Infras["n2"]
	in.Kind = config.KindCCC
	e.m.cfg.Infras["n2"] = in
	e.m.ed.path = "/etc/auto.appl"
	if n, _ := e.m.applyScope(); n != 1 {
		t.Errorf("auto.appl 은 CCC 를 뺀 1개에 적용됩니다: %d", n)
	}
	e.m.ed.path = "/etc/ntp.conf"
	if n, _ := e.m.applyScope(); n != 2 {
		t.Errorf("다른 파일은 CCC 도 센다: %d", n)
	}
}

func TestEditKeyFooterOnlyWhenEnabled(t *testing.T) {
	m := toReview(t)
	m.SetPreview("", false)
	if strings.Contains(screen(m), "e 양식 편집") {
		t.Error("연결하지 않으면 e 양식 편집을 안내하지 않습니다")
	}
	m.SetTemplateEdit(TemplateEdit{ConfigPath: filepath.Join(t.TempDir(), "c.conf")})
	mustShow(t, m, "e 양식 편집")
}

func TestDiffLines(t *testing.T) {
	got := diffLines([]string{"a", "b", "c", "d"}, []string{"a", "x", "c", "d", "e"})
	want := []diffOp{{'-', "b"}, {'+', "x"}, {'+', "e"}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %v != %v", i, got[i], want[i])
		}
	}
	if d := diffLines([]string{"a"}, []string{"a"}); len(d) != 0 {
		t.Errorf("같으면 비어야 합니다: %v", d)
	}
}

func TestEditorCommand(t *testing.T) {
	none := func(string) (string, error) { return "", os.ErrNotExist }
	only := func(want string) func(string) (string, error) {
		return func(n string) (string, error) {
			if n == want {
				return "/usr/bin/" + n, nil
			}
			return "", os.ErrNotExist
		}
	}
	cases := []struct {
		env  string
		look func(string) (string, error)
		want string
		err  bool
	}{
		{"nano -w", only("vim"), "nano -w", false},
		{"", only("vim"), "/usr/bin/vim", false},
		{"  ", only("vi"), "/usr/bin/vi", false},
		{"", none, "", true},
	}
	for _, c := range cases {
		got, err := editorCommand(c.env, c.look)
		if (err != nil) != c.err || strings.Join(got, " ") != c.want {
			t.Errorf("%q: %v %v", c.env, got, err)
		}
	}
}

func TestMaskCoversManualInput(t *testing.T) {
	const pw = "SECRET_pw_9"
	for _, kind := range []Kind{KindFull, KindOnce} {
		var m *Model
		if kind == KindOnce {
			m = NewKind(loadText(t, confText()), "", KindOnce)
		} else {
			m = newModel(t, confText(), "")
		}
		m.SetPreview("", true)
		m.SetSize(120, 80)
		put(m, "10.0.0.11", "10.0.0.12", "")
		put(m, "svc")
		typ(m, pw)
		s := screen(m)
		if strings.Contains(s, pw) || !strings.Contains(s, "["+strings.Repeat("*", len(pw))) {
			t.Errorf("입력 칸의 bindpw 를 가려야 합니다\n%s", s)
		}
		if strings.Contains(s, "bindpw = "+pw) {
			t.Errorf("미리보기의 bindpw 를 가려야 합니다\n%s", s)
		}
		mustShow(t, m, "bindpw = "+render.MaskedSecret)
		press(m, KeyEnter)
		if kind == KindOnce {
			put(m, "10.0.1.1", "10.0.1.2", "", "", "", "")
			put(m, "stor-once", "/appl_once", "")
		} else {
			put(m, "10.0.1.1", "", "", "ntp1.example.com", "", "")
			press(m, KeyEnter)
			for _, n := range []string{"mr", "dsrb", "dsrc", "hpc"} {
				press(m, KeyEnter)
				put(m, "uri2,uri1,uri3", "stor-"+n, "/appl_"+n, "")
			}
			press(m, KeyDown, KeyEnter)
		}
		if m.step != stepReview {
			t.Fatalf("단계 %d\n%s", m.step, screen(m))
		}
		s = screen(m)
		if strings.Contains(s, pw) {
			t.Errorf("최종 확인 어디에도 bindpw 가 보이면 안 됩니다\n%s", s)
		}
		mustShow(t, m, "bindpw "+render.MaskedSecret)
		// 가려도 입력한 값은 그대로 저장됩니다.
		if got := m.Draft("x").Infra.BindPW; got != pw {
			t.Errorf("입력한 bindpw %q", got)
		}
		// 스크롤해서 모든 줄을 확인합니다.
		for i := 0; i < 10; i++ {
			press(m, KeyPgDn)
			if strings.Contains(screen(m), pw) {
				t.Fatalf("스크롤한 화면에 bindpw\n%s", screen(m))
			}
		}
	}
}

func TestMaskInTemplateDiff(t *testing.T) {
	e := newEditEnv(t, "")
	e.m.SetPreview(e.dir, true)
	e.edit = func(cur string) string { return "uri {uri1}\nbindpw LITERAL_pw_1\n" }
	e.selectFile("/etc/nslcd.conf")
	e.pressE()
	s := screen(e.m)
	if strings.Contains(s, "LITERAL_pw_1") || !strings.Contains(s, "+ bindpw "+render.MaskedSecret) {
		t.Errorf("diff 의 bindpw 값은 가려야 합니다 (변수 {bindpw} 는 그대로)\n%s", s)
	}
}

func TestMaskLineAndCCCHelp(t *testing.T) {
	m := NewKind(loadText(t, confText()), "", KindCCC)
	m.SetPreview("", true)
	if got := m.helpOf(&m.ldap[4]); strings.Contains(got, "그대로 보이니") || !strings.Contains(got, "가려") {
		t.Errorf("도움말 %q", got)
	}
	if got := m.maskLine("infra.x.bindpw = abc"); got != "infra.x.bindpw = "+render.MaskedSecret {
		t.Errorf("%q", got)
	}
	for _, l := range []string{"bindpw {bindpw}", `secret="{bindpw}"`, "server {ntp1}"} {
		if got := maskSecretLine(l); got != l {
			t.Errorf("변수만 있는 줄은 그대로: %q -> %q", l, got)
		}
	}
	if got := m.maskLine("infra.x.dns = abc"); got != "infra.x.dns = abc" {
		t.Errorf("%q", got)
	}
}
