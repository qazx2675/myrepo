package render

import (
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/config"
)

func previewCfg() *config.Config {
	site := config.Site{Name: "a1", URIOrder: []string{"uri1", "uri2", "uri3"}, Storage: "st1", Mountpoint: "/appl", WapplMount: "/wappl"}
	mk := func(name, kind, dn, pw string) config.Infra {
		return config.Infra{
			Name: name, Kind: kind, DNS: []string{"10.0.0.1", "10.0.0.2"}, NTP: []string{"10.0.1.1"},
			URI:    map[string]string{"uri1": "ldap://u1/", "uri2": "ldap://u2/", "uri3": "NONE"},
			BindDN: dn, BindPW: pw, Sites: map[string]config.Site{"a1": site}, Templates: map[string]config.Template{},
		}
	}
	return &config.Config{Infras: map[string]config.Infra{
		"std": mk("std", "", "uid=x,dc=e", "pw-secret-1"),
		"ccc": mk("ccc", config.KindCCC, "uid=ccc{N},dc=e", "pw{N}"),
	}}
}

func loadTestBase(t *testing.T) *config.Base {
	t.Helper()
	b, err := config.LoadBase(filepath.Join("testdata", "preview"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func find(t *testing.T, fs []PreviewFile, path string) PreviewFile {
	t.Helper()
	for _, f := range fs {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("%s 가 없습니다", path)
	return PreviewFile{}
}

func TestLoadBase(t *testing.T) {
	b := loadTestBase(t)
	if len(b.Files) != 5 {
		t.Errorf("표준본 파일 수 = %d, 5 이어야 합니다: %v", len(b.Files), b.Files)
	}
	if _, ok := b.Get("/etc/chrony.conf"); ok {
		t.Error("없는 파일이 있는 것으로 읽혔습니다")
	}
	if p := b.Problem("/etc/resolv.conf"); !strings.Contains(p, "{dnsx}") {
		t.Errorf("모르는 변수 오류가 없습니다: %q", p)
	}
	if _, ok := b.Get("/etc/resolv.conf"); ok {
		t.Error("변수 오류 파일은 Files 에 없어야 합니다")
	}
	var nilBase *config.Base
	if _, ok := nilBase.Get("/etc/ntp.conf"); ok || nilBase.Problem("/etc/ntp.conf") != "" {
		t.Error("nil Base 는 비어 있어야 합니다")
	}
}

func TestPreviewGroups(t *testing.T) {
	fs, err := Preview(previewCfg(), "std", "a1", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"common": {"/etc/openldap/ldap.conf", "/etc/autofs.conf", "/etc/autofs_ldap_auth.conf", "/etc/resolv.conf", "/etc/auto.appl"},
		"el8":    {"/etc/sssd/sssd.conf", "/etc/chrony.conf"},
		"el7":    {"/etc/nslcd.conf", "/etc/ntp.conf"},
	}
	got := map[string][]string{}
	for _, f := range fs {
		got[f.GroupDir] = append(got[f.GroupDir], f.Path)
	}
	for g, w := range want {
		if strings.Join(got[g], " ") != strings.Join(w, " ") {
			t.Errorf("%s 묶음 = %v, want %v", g, got[g], w)
		}
	}
	if len(fs) != len(config.TemplatePaths) {
		t.Errorf("파일 수 = %d, TemplatePaths = %d", len(fs), len(config.TemplatePaths))
	}
}

func TestPreviewNoBaseChangedLines(t *testing.T) {
	fs, err := Preview(previewCfg(), "std", "a1", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/etc/openldap/ldap.conf": "URI ldap://u1/ ldap://u2/|binddn uid=x,dc=e|bindpw pw-secret-1",
		"/etc/autofs.conf":        `ldap_uri = "ldap://u1/ ldap://u2/"`,
		"/etc/sssd/sssd.conf":     "ldap_uri = ldap://u1/ ldap://u2/|ldap_default_bind_dn = uid=x,dc=e|ldap_default_authtok = pw-secret-1",
		"/etc/nslcd.conf":         "uri ldap://u1/ ldap://u2/|binddn uid=x,dc=e|bindpw pw-secret-1",
		"/etc/resolv.conf":        "nameserver 10.0.0.1|nameserver 10.0.0.2",
		"/etc/chrony.conf":        "server 10.0.1.1 iburst",
		"/etc/ntp.conf":           "server 10.0.1.1 iburst",
		"/etc/auto.appl":          "/appl\t-ro,hard,tcp,vers=3\tst1:/appl|/wappl\t-rw,hard,tcp,vers=3\tst1:/wappl",
	} {
		f := find(t, fs, path)
		if f.Source != SourceNoBase || !strings.Contains(f.Note, "표준본 없음 — 불러오기 필요") {
			t.Errorf("%s: Source=%q Note=%q", path, f.Source, f.Note)
		}
		if g := strings.Join(f.Lines, "|"); g != want {
			t.Errorf("%s:\n got %q\nwant %q", path, g, want)
		}
	}
	x := find(t, fs, "/etc/autofs_ldap_auth.conf")
	if len(x.Lines) != 8 || x.Lines[5] != `    user="uid=x,dc=e"` || x.Lines[6] != `    secret="pw-secret-1"` {
		t.Errorf("autofs_ldap_auth: %q", x.Lines)
	}
}

func TestPreviewBase(t *testing.T) {
	fs, err := Preview(previewCfg(), "std", "a1", loadTestBase(t), false)
	if err != nil {
		t.Fatal(err)
	}
	f := find(t, fs, "/etc/sssd/sssd.conf")
	if f.Source != SourceBase || !strings.Contains(f.Note, "정해진 줄만 바뀝니다") {
		t.Errorf("Source=%q Note=%q", f.Source, f.Note)
	}
	if !strings.Contains(strings.Join(f.Lines, "\n"), "ldap_default_authtok = pw-secret-1") ||
		!strings.Contains(strings.Join(f.Lines, "\n"), "ldap_uri = ldap://u1/, ldap://u2/") {
		t.Errorf("값이 안 들어갔습니다: %q", f.Lines)
	}
	if n := find(t, fs, "/etc/ntp.conf"); strings.Join(n.Lines, "|") != "driftfile /var/lib/ntp/drift|server 10.0.1.1 iburst" {
		t.Errorf("ntp 표준본: %q", n.Lines)
	}
	// 변수 오류 표준본은 표준본 없음으로 떨어지고 이유를 알려 줍니다.
	r := find(t, fs, "/etc/resolv.conf")
	if r.Source != SourceNoBase || !strings.Contains(r.Note, "{dnsx}") {
		t.Errorf("resolv: Source=%q Note=%q", r.Source, r.Note)
	}
}

func TestPreviewTemplatePriority(t *testing.T) {
	cfg := previewCfg()
	in := cfg.Infras["std"]
	in.Templates["/etc/openldap/ldap.conf"] = config.Template{Path: "/etc/openldap/ldap.conf", Body: "URI {uri1}\n", File: "c", Line: 1}
	in.Templates["/etc/ntp.conf"] = config.Template{Path: "/etc/ntp.conf", Infra: "std", Body: "server {ntp1}\n", File: "c", Line: 5}
	cfg.Infras["std"] = in

	fs, err := Preview(cfg, "std", "a1", loadTestBase(t), false)
	if err != nil {
		t.Fatal(err)
	}
	c := find(t, fs, "/etc/openldap/ldap.conf")
	if c.Source != SourceCommonTemplate || strings.Join(c.Lines, "|") != "URI ldap://u1/" || c.Note != "" {
		t.Errorf("공통 양식이 표준본보다 먼저여야 합니다: %+v", c)
	}
	n := find(t, fs, "/etc/ntp.conf")
	if n.Source != SourceInfraTemplate || strings.Join(n.Lines, "|") != "server 10.0.1.1" {
		t.Errorf("전용 양식이 먼저여야 합니다: %+v", n)
	}
	if b := find(t, fs, "/etc/autofs.conf"); b.Source != SourceBase {
		t.Errorf("양식이 없으면 표준본: %+v", b)
	}
}

func TestPreviewTemplateError(t *testing.T) {
	cfg := previewCfg()
	in := cfg.Infras["std"]
	in.Templates["/etc/ntp.conf"] = config.Template{Path: "/etc/ntp.conf", Body: "server {nope}\n", File: "c.conf", Line: 3}
	cfg.Infras["std"] = in
	fs, err := Preview(cfg, "std", "a1", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	n := find(t, fs, "/etc/ntp.conf")
	if n.Lines != nil || !strings.Contains(n.Note, "c.conf:4") {
		t.Errorf("양식 오류는 Note 로: %+v", n)
	}
	if find(t, fs, "/etc/chrony.conf").Source != SourceNoBase {
		t.Error("다른 파일은 계속 만들어야 합니다")
	}
}

func TestPreviewCCC(t *testing.T) {
	fs, err := Preview(previewCfg(), "ccc", "a1", loadTestBase(t), false)
	if err != nil {
		t.Fatal(err)
	}
	a := find(t, fs, "/etc/auto.appl")
	if a.Source != SourceSkipped || a.Lines != nil || !strings.Contains(a.Note, "백업 후 제거") {
		t.Errorf("auto.appl: %+v", a)
	}
	l := find(t, fs, "/etc/openldap/ldap.conf")
	if g := strings.Join(l.Lines, "|"); !strings.Contains(g, "binddn uid=ccc{N},dc=e") || !strings.Contains(g, "bindpw pw{N}") {
		t.Errorf("CCC 의 {N} 이 남아야 합니다: %q", g)
	}
	n := find(t, fs, "/etc/nslcd.conf")
	if !strings.Contains(strings.Join(n.Lines, "|"), "binddn uid=ccc{N},dc=e") {
		t.Errorf("nslcd: %q", n.Lines)
	}
	x := find(t, fs, "/etc/autofs_ldap_auth.conf")
	if x.Lines[5] != `    user="uid=ccc{N},dc=e"` {
		t.Errorf("autofs_ldap_auth: %q", x.Lines)
	}
}

func TestPreviewMask(t *testing.T) {
	for _, base := range []*config.Base{nil, loadTestBase(t)} {
		fs, err := Preview(previewCfg(), "std", "a1", base, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			all := strings.Join(f.Lines, "\n")
			if strings.Contains(all, "pw-secret-1") {
				t.Errorf("%s 에 비밀번호가 보입니다", f.Path)
			}
		}
		if g := strings.Join(find(t, fs, "/etc/openldap/ldap.conf").Lines, "|"); !strings.Contains(g, "bindpw "+MaskedSecret) {
			t.Errorf("가려진 값이 없습니다: %q", g)
		}
		if g := strings.Join(find(t, fs, "/etc/autofs_ldap_auth.conf").Lines, "|"); base == nil && !strings.Contains(g, `secret="********"`) {
			t.Errorf("autofs_ldap_auth: %q", g)
		}
	}
	fs, _ := Preview(previewCfg(), "ccc", "a1", nil, true)
	if g := strings.Join(find(t, fs, "/etc/nslcd.conf").Lines, "|"); !strings.Contains(g, "binddn uid=ccc{N},dc=e") || strings.Contains(g, "pw{N}") {
		t.Errorf("CCC 마스크: binddn 의 {N} 은 보이고 bindpw 는 가려져야 합니다: %q", g)
	}
}

func TestPreviewUnknown(t *testing.T) {
	if _, err := Preview(previewCfg(), "nope", "a1", nil, false); err == nil {
		t.Error("없는 인프라는 오류여야 합니다")
	}
	if _, err := Preview(previewCfg(), "std", "zz", nil, false); err == nil {
		t.Error("없는 사이트는 오류여야 합니다")
	}
}
