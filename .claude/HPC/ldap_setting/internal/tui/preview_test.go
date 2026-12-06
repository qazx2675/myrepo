package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/config"
	"ldap-automation/internal/render"
)

// toReview 는 직접 입력으로 최종 확인까지 간 화면입니다. 미리보기가 한눈에 보이게 크게 만듭니다.
func toReview(t *testing.T) *Model {
	t.Helper()
	m := newModel(t, confText(), "")
	fillDirect(m)
	press(m, KeyDown, KeyEnter)
	if m.step != stepReview {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	m.SetSize(120, 80)
	return m
}

// baseDir 는 표준본 파일을 몇 개 둔 설정 파일 폴더입니다.
func baseDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, body := range files {
		f := filepath.Join(dir, "base", filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const ssdBase = "[domain/default]\nldap_uri = {uri1} {uri2} {uri3}\nldap_default_authtok = {bindpw}\n"

func TestPreviewListInReview(t *testing.T) {
	m := toReview(t)
	m.SetPreview(baseDir(t, map[string]string{"el8/etc/sssd/sssd.conf": ssdBase}), false)
	mustShow(t, m, "[설정 파일 미리보기]", "사이트 MR (1/4)", "-- 공통 --", "-- RHEL 8·9 --", "-- RHEL 6·7 --",
		"[+] /etc/openldap/ldap.conf (표준본 없음 - 불러오기 필요)",
		"[+] /etc/sssd/sssd.conf (표준본(참고용))",
		"[+] /etc/nslcd.conf", "Tab/Shift+Tab 파일 고르기", "Enter 펼침/접기", "좌/우 사이트")
	if n := strings.Count(screen(m), "[+] /etc/"); n != 9 {
		t.Errorf("파일 줄 %d개, 9개여야 합니다\n%s", n, screen(m))
	}
	if strings.Contains(screen(m), "준비 중") || strings.Contains(strings.ReplaceAll(screen(m), "Esc", ""), " e ") {
		t.Errorf("e 키는 안내하지 않습니다\n%s", screen(m))
	}
	checkBounds(t, m, m.View())
}

func TestPreviewExpandAndNote(t *testing.T) {
	m := toReview(t)
	m.SetPreview(baseDir(t, map[string]string{"el8/etc/sssd/sssd.conf": ssdBase}), false)
	// 표준본 없음: 첫 파일(ldap.conf)을 펼치면 도구가 바꾸는 줄만 보이고 안내가 붙습니다.
	press(m, KeyEnter)
	mustShow(t, m, "[-] /etc/openldap/ldap.conf", "표준본 없음 — 불러오기 필요", "도구가 바꾸는 줄만", "binddn uid=svc,"+suffix, "bindpw "+testPW)
	press(m, KeyEnter)
	if s := screen(m); strings.Contains(s, "binddn uid=svc") || !strings.Contains(s, "[+] /etc/openldap/ldap.conf") {
		t.Errorf("접히지 않았습니다\n%s", s)
	}
	// 표준본: sssd.conf 는 여섯 번째 파일입니다.
	press(m, KeyTab, KeyTab, KeyTab, KeyTab, KeyTab, KeyEnter)
	if got := m.SelectedPath(); got != "/etc/sssd/sssd.conf" {
		t.Fatalf("고른 파일 %q", got)
	}
	mustShow(t, m, "[-] /etc/sssd/sssd.conf", "참고용입니다. 실제 적용은 정해진 줄만 바뀝니다", "ldap_uri = ldap://10.0.0.12/ ldap://10.0.0.11/")
	// Shift+Tab 은 거꾸로, 처음에서 한 번 더 누르면 마지막 파일입니다.
	press(m, KeyShiftTab, KeyShiftTab, KeyShiftTab, KeyShiftTab, KeyShiftTab, KeyShiftTab)
	if got := m.SelectedPath(); got != "/etc/ntp.conf" {
		t.Errorf("고른 파일 %q", got)
	}
}

func TestPreviewSiteSwitch(t *testing.T) {
	m := toReview(t)
	var sites []string
	m.pv.fn = func(cfg *config.Config, name, site string, b *config.Base, mask bool) ([]render.PreviewFile, error) {
		sites = append(sites, site)
		return render.Preview(cfg, name, site, b, mask)
	}
	mustShow(t, m, "사이트 MR (1/4)")
	press(m, KeyRight)
	mustShow(t, m, "사이트 DSR-B (2/4)")
	press(m, KeyLeft, KeyLeft)
	mustShow(t, m, "사이트 HPC (4/4)")
	press(m, KeyEnter)
	mustShow(t, m, "/appl = stor-hpc:/appl_hpc")
	if strings.Join(sites, ",") != "MR,DSR-B,HPC" {
		t.Errorf("Preview 호출 %v", sites)
	}
}

func TestPreviewMask(t *testing.T) {
	for _, mask := range []bool{false, true} {
		m := toReview(t)
		m.SetPreview("", mask)
		press(m, KeyEnter)
		s := screen(m)
		s = s[strings.Index(s, "[설정 파일 미리보기]"):] // 미리보기 영역만 봅니다
		if mask && (strings.Contains(s, testPW) || !strings.Contains(s, "bindpw "+render.MaskedSecret)) {
			t.Errorf("bindpw 를 가려야 합니다\n%s", s)
		}
		if !mask && !strings.Contains(s, "bindpw "+testPW) {
			t.Errorf("bindpw 가 보여야 합니다\n%s", s)
		}
	}
}

func TestPreviewCachedPerInput(t *testing.T) {
	m := toReview(t)
	calls := 0
	m.pv.fn = func(cfg *config.Config, name, site string, b *config.Base, mask bool) ([]render.PreviewFile, error) {
		calls++
		return render.Preview(cfg, name, site, b, mask)
	}
	for i := 0; i < 3; i++ {
		m.View()
	}
	press(m, KeyTab, KeyTab, KeyEnter, KeyDown, KeyUp, KeyEnter)
	m.View()
	if calls != 1 {
		t.Fatalf("같은 입력인데 Preview 를 %d번 불렀습니다", calls)
	}
	press(m, KeyRight)
	m.View()
	press(m, KeyLeft)
	m.View()
	if calls != 2 {
		t.Fatalf("사이트를 바꿨다 돌아와도 한 번씩만 불러야 합니다: %d", calls)
	}
	// 앞 단계로 갔다가 값을 바꿔 다시 오면 새로 계산합니다.
	press(m, KeyEsc, KeyEsc)
	m.step = stepReview
	m.pv.reset()
	m.View()
	if calls != 3 {
		t.Fatalf("화면에 다시 들어오면 새로 계산해야 합니다: %d", calls)
	}
}

func TestPreviewBaseLoadedOnce(t *testing.T) {
	dir := baseDir(t, map[string]string{"el8/etc/sssd/sssd.conf": ssdBase})
	m := toReview(t)
	m.SetPreview(dir, false)
	m.View()
	if err := os.Remove(filepath.Join(dir, "base", "el8", "etc", "sssd", "sssd.conf")); err != nil {
		t.Fatal(err)
	}
	press(m, KeyRight, KeyLeft)
	mustShow(t, m, "[+] /etc/sssd/sssd.conf (표준본(참고용))")
}

func TestPreviewErrorShown(t *testing.T) {
	m := toReview(t)
	m.pv.fn = func(*config.Config, string, string, *config.Base, bool) ([]render.PreviewFile, error) {
		return nil, errors.New("시험 오류")
	}
	mustShow(t, m, "[오류] 시험 오류")
	press(m, KeyTab, KeyEnter) // 파일이 없어도 멈추지 않습니다
}

func TestPreviewEditHook(t *testing.T) {
	m := toReview(t)
	var got []string
	press(m, KeyTab) // 훅이 없으면 e 는 아무 파일도 건드리지 않습니다
	typ(m, "e")
	m.SetEditHook(func(p string) { got = append(got, p) })
	typ(m, "e")
	if len(got) != 1 || got[0] != "/etc/autofs.conf" {
		t.Errorf("e 훅 %v", got)
	}
}

func TestPreviewKeysKeepReviewKeys(t *testing.T) {
	m := toReview(t)
	m.SetSize(80, 24)
	press(m, KeyPgDn)
	if m.scroll == 0 {
		t.Error("PgDn 스크롤이 동작하지 않습니다")
	}
	press(m, KeyTab, KeyTab, KeyTab, KeyTab, KeyTab, KeyTab)
	if got := m.SelectedPath(); got != "/etc/chrony.conf" {
		t.Fatalf("고른 파일 %q", got)
	}
	// 고른 파일 줄이 화면 안에 보여야 합니다.
	mustShow(t, m, "> [+] /etc/chrony.conf")
	if act := typ(m, "y"); act != ActNone || m.dlg != dlgName {
		t.Errorf("y 는 저장 이름 입력으로 가야 합니다: act=%d dlg=%d", act, m.dlg)
	}
}

func TestPreviewCCC(t *testing.T) {
	m := NewKind(loadText(t, confText()), "", KindCCC)
	put(m, "ccc1", "10.3.0.1", "10.3.0.2", "", "ccc{N}_search", "21_Ccc{N}")
	put(m, "10.3.1.1", "10.3.1.2", "", "", "", "")
	press(m, KeyEnter) // VIP 없음
	put(m, "uri1,uri2,uri3", "uri2,uri1,uri3", "uri1,uri2,uri3", "uri2,uri1,uri3")
	if m.step != stepReview {
		t.Fatalf("단계 %d\n%s", m.step, screen(m))
	}
	m.SetSize(120, 80)
	mustShow(t, m, "(적용 안 함)")
	press(m, KeyTab, KeyTab, KeyTab, KeyTab, KeyEnter) // auto.appl
	mustShow(t, m, "[-] /etc/auto.appl", "적용 안 함(백업 후 제거)")
	press(m, KeyShiftTab, KeyShiftTab, KeyShiftTab, KeyShiftTab, KeyEnter) // openldap/ldap.conf
	mustShow(t, m, "binddn uid=ccc{N}_search,"+suffix, "bindpw 21_Ccc{N}")
	for _, l := range m.View().Lines {
		if strings.Contains(l.Text, "bindpw 21_Ccc{N}") {
			if len(l.Spans) != 1 || l.Spans[0].Style != Hint || l.Text[l.Spans[0].Start:l.Spans[0].End] != "{N}" {
				t.Errorf("{N} 은 노란색이어야 합니다: %+v", l)
			}
		}
	}
}

func TestPreviewOnly(t *testing.T) {
	cfg := loadText(t, confText())
	if _, err := NewPreview(cfg, "", "없는이름", false); err == nil {
		t.Fatal("없는 인프라는 오류여야 합니다")
	}
	m, err := NewPreview(cfg, baseDir(t, map[string]string{"el8/etc/sssd/sssd.conf": ssdBase}), "base", true)
	if err != nil {
		t.Fatal(err)
	}
	m.SetSize(120, 80)
	mustShow(t, m, "LDAP 설정 파일 미리보기: base", "사이트 a1 (1/2)", "[+] /etc/sssd/sssd.conf (표준본(참고용))", "Esc 나가기")
	if s := screen(m); strings.Contains(s, "y 저장") || strings.Contains(s, "이전 단계") {
		t.Errorf("독립 화면에는 저장 키가 없습니다\n%s", s)
	}
	press(m, KeyRight)
	mustShow(t, m, "사이트 a2 (2/2)")
	press(m, KeyTab, KeyEnter)
	mustShow(t, m, "[-] /etc/autofs.conf")
	if typ(m, "y") != ActNone {
		t.Error("y 로 저장하면 안 됩니다")
	}
	if press(m, KeyEsc) != ActCancel {
		t.Error("Esc 로 나가야 합니다")
	}
	checkBounds(t, m, m.View())
}

func TestHintSpans(t *testing.T) {
	sp := hintSpans("uid=ccc{N}_x {N}")
	if len(sp) != 2 || sp[0].Start != 7 || sp[1].Start != 13 {
		t.Errorf("%+v", sp)
	}
}
