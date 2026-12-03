package config

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const cccGood = `
site.MR.uri_order    = uri1,uri2,uri3
site.DSR-B.uri_order = uri2,uri1,uri3
site.HPC.uri_order   =

infra.ccc1.kind   = ccc
infra.ccc1.dns    = 10.10.3.10, 10.10.3.11
infra.ccc1.ntp    = 10.20.3.10
infra.ccc1.uri1   = ldap://10.10.3.20/
infra.ccc1.uri2   = ldap://10.10.3.21/
infra.ccc1.uri3   = NONE
infra.ccc1.binddn = uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com
infra.ccc1.bindpw = 21_Ccc{N}
infra.ccc1.default_site = MR

infra.ccc1.vip.vip1.net = 10.3.10.0/24
infra.ccc1.vip.vip1.dns = 10.3.1.1, 10.3.1.2
infra.ccc1.vip.vip1.ntp = 10.3.2.1
`

func TestCCCLoadGood(t *testing.T) {
	c, err := Load(write(t, cccGood))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["ccc1"]
	if in.Kind != KindCCC || !in.IsCCC() {
		t.Fatalf("kind = %q, IsCCC = %v", in.Kind, in.IsCCC())
	}
	if err := in.Ready(); err != nil {
		t.Fatalf("Ready 오류: %v", err)
	}
	if in.BindDN != "uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com" || in.BindPW != "21_Ccc{N}" {
		t.Errorf("양식 값이 달라졌습니다: binddn=%q bindpw=%q", in.BindDN, in.BindPW)
	}
	if got := strings.Join(in.URIList("MR"), " "); got != "ldap://10.10.3.20/ ldap://10.10.3.21/" {
		t.Errorf("MR URI = %q", got)
	}
	if got := strings.Join(in.URIList("DSR-B"), " "); got != "ldap://10.10.3.21/ ldap://10.10.3.20/" {
		t.Errorf("DSR-B URI = %q", got)
	}
	if got := in.URIList("HPC"); len(got) != 0 {
		t.Errorf("비어 있는 공통 순서 HPC 의 URI = %v", got)
	}
	if !in.HasVIP() || len(in.VIPs) != 1 {
		t.Fatalf("VIP = %+v", in.VIPs)
	}
	if v, ok := in.VIPFor(netip.MustParseAddr("10.3.10.5")); !ok || v.Name != "vip1" {
		t.Errorf("VIPFor = %+v, %v", v, ok)
	}

	// bindpw 에는 {N} 이 없어도 됩니다.
	noPH := strings.Replace(cccGood, "21_Ccc{N}", "fixed_pw", 1)
	c, err = Load(write(t, noPH))
	if err != nil {
		t.Fatalf("bindpw 에 {N} 이 없는데 로드 실패: %v", err)
	}
	if c.Infras["ccc1"].BindPW != "fixed_pw" {
		t.Errorf("BindPW = %q", c.Infras["ccc1"].BindPW)
	}
}

func TestCCCLoadErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"binddn 에 {N} 없음": {
			strings.Replace(cccGood, "uid=ccc{N}_search", "uid=ccc1_search", 1),
			"{N}",
		},
		"kind 오타(cccc)": {
			strings.Replace(cccGood, "infra.ccc1.kind   = ccc", "infra.ccc1.kind   = cccc", 1),
			"kind",
		},
		"kind 대문자(CCC)": {
			strings.Replace(cccGood, "infra.ccc1.kind   = ccc", "infra.ccc1.kind   = CCC", 1),
			"kind",
		},
		"kind 알 수 없는 값": {
			strings.Replace(cccGood, "infra.ccc1.kind   = ccc", "infra.ccc1.kind   = normal", 1),
			"kind",
		},
		"사이트 storage 키": {
			cccGood + "\ninfra.ccc1.site.MR.storage = stor1\n",
			"infra.ccc1.site.MR.storage",
		},
		"사이트 mountpoint 키": {
			cccGood + "\ninfra.ccc1.site.MR.mountpoint = /appl1\n",
			"infra.ccc1.site.MR.mountpoint",
		},
		"사이트 wappl_mount 키": {
			cccGood + "\ninfra.ccc1.site.MR.wappl_mount = /wappl1\n",
			"infra.ccc1.site.MR.wappl_mount",
		},
		"사이트 uri_order 키": {
			cccGood + "\ninfra.ccc1.site.MR.uri_order = uri1,uri2\n",
			"infra.ccc1.site.MR.uri_order",
		},
	} {
		_, err := Load(write(t, tc.body))
		if err == nil {
			t.Errorf("%s: 오류가 나지 않았습니다", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: 오류에 %q 가 없습니다: %v", name, tc.want, err)
		}
	}
}

func TestCCCCommonOrderReady(t *testing.T) {
	// 공통 순서가 모두 비어 있어도 읽기는 통과하고, 다른 인프라에는 영향이 없어야 합니다.
	emptyOrders := strings.Replace(cccGood, "site.MR.uri_order    = uri1,uri2,uri3", "site.MR.uri_order    =", 1)
	emptyOrders = strings.Replace(emptyOrders, "site.DSR-B.uri_order = uri2,uri1,uri3", "site.DSR-B.uri_order =", 1)
	c, err := Load(write(t, good+emptyOrders))
	if err != nil {
		t.Fatalf("공통 순서 없는 CCC 때문에 읽기가 실패했습니다: %v", err)
	}
	if err := c.Infras["zxcv"].Ready(); err != nil {
		t.Errorf("zxcv 는 쓸 수 있어야 합니다: %v", err)
	}
	if err := c.Infras["ccc1"].Ready(); err == nil || !strings.Contains(err.Error(), "site.MR.uri_order") {
		t.Errorf("공통 순서가 비어 있는데 Ready 오류가 다릅니다: %v", err)
	}

	// 값이 있는 uri3 이 공통 순서에서 빠져 있으면 Ready 가 막아야 합니다.
	withURI3 := strings.Replace(cccGood, "infra.ccc1.uri3   = NONE", "infra.ccc1.uri3   = ldap://10.10.3.22/", 1)
	withURI3 = strings.Replace(withURI3, "site.MR.uri_order    = uri1,uri2,uri3", "site.MR.uri_order    = uri1,uri2", 1)
	c, err = Load(write(t, withURI3))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Infras["ccc1"].Ready()
	if err == nil || !strings.Contains(err.Error(), "site.MR.uri_order") || !strings.Contains(err.Error(), "uri3") {
		t.Errorf("uri3 누락을 Ready 에서 잡지 못했습니다: %v", err)
	}
}

func TestCheckCCCNumber(t *testing.T) {
	for _, ok := range []string{"0", "1", "7", "12", "007", "999"} {
		if err := CheckCCCNumber(ok); err != nil {
			t.Errorf("%q 는 허용되어야 합니다: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1234", "a", "1a", "a1", " 1", "1 ", "-1", "+1", "1\n", "12.3"} {
		if err := CheckCCCNumber(bad); err == nil {
			t.Errorf("%q 는 오류여야 합니다", bad)
		}
	}
}

func TestWithCCCNumber(t *testing.T) {
	c, err := Load(write(t, cccGood))
	if err != nil {
		t.Fatal(err)
	}
	orig := c.Infras["ccc1"]

	got1, err := orig.WithCCCNumber("1")
	if err != nil {
		t.Fatal(err)
	}
	if got1.BindDN != "uid=ccc1_search,ou=user,ou=system,dc=example,dc=com" || got1.BindPW != "21_Ccc1" {
		t.Errorf("1 치환 결과: binddn=%q bindpw=%q", got1.BindDN, got1.BindPW)
	}
	if !got1.IsCCC() {
		t.Errorf("치환 뒤에도 Kind 는 유지되어야 합니다: %q", got1.Kind)
	}

	got007, err := orig.WithCCCNumber("007")
	if err != nil {
		t.Fatal(err)
	}
	if got007.BindDN != "uid=ccc007_search,ou=user,ou=system,dc=example,dc=com" || got007.BindPW != "21_Ccc007" {
		t.Errorf("007 치환 결과: binddn=%q bindpw=%q", got007.BindDN, got007.BindPW)
	}

	// 원본은 바뀌지 않아야 합니다.
	if orig.BindDN != "uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com" || orig.BindPW != "21_Ccc{N}" {
		t.Errorf("원본이 바뀌었습니다: binddn=%q bindpw=%q", orig.BindDN, orig.BindPW)
	}

	// {N} 이 여러 번 나와도 모두 바뀌고, bindpw 에 {N} 이 없으면 그대로 남습니다.
	multi := orig
	multi.BindDN = "uid=ccc{N}_search,ou=ccc{N},dc=example,dc=com"
	multi.BindPW = "fixed_pw"
	gotM, err := multi.WithCCCNumber("42")
	if err != nil {
		t.Fatal(err)
	}
	if gotM.BindDN != "uid=ccc42_search,ou=ccc42,dc=example,dc=com" || gotM.BindPW != "fixed_pw" {
		t.Errorf("복수 {N} 치환 결과: binddn=%q bindpw=%q", gotM.BindDN, gotM.BindPW)
	}

	// 잘못된 숫자는 오류입니다.
	for _, bad := range []string{"", "1234", "abc"} {
		if _, err := orig.WithCCCNumber(bad); err == nil {
			t.Errorf("잘못된 숫자 %q 인데 오류가 나지 않았습니다", bad)
		}
	}

	// 일반 인프라의 binddn/bindpw 에 {N} 이 있어도 문자열 그대로 로드됩니다.
	normalBody := strings.Replace(good, "infra.zxcv.binddn = uid=x,dc=e,dc=c", "infra.zxcv.binddn = uid=x{N},dc=e,dc=c", 1)
	normalBody = strings.Replace(normalBody, "infra.zxcv.bindpw = pw", "infra.zxcv.bindpw = pw{N}", 1)
	nc, err := Load(write(t, normalBody))
	if err != nil {
		t.Fatalf("일반 인프라의 {N} 로드 실패: %v", err)
	}
	normal := nc.Infras["zxcv"]
	if normal.IsCCC() || normal.BindDN != "uid=x{N},dc=e,dc=c" || normal.BindPW != "pw{N}" {
		t.Errorf("일반 인프라의 {N} 이 달라졌습니다: %+v", normal)
	}
	if _, err := normal.WithCCCNumber("1"); err == nil {
		t.Error("일반 인프라에 WithCCCNumber 를 부르면 오류여야 합니다")
	}
}

func TestCCCDraftRoundTrip(t *testing.T) {
	// 1. 로드한 CCC 인프라를 그대로 다시 저장(compose + verifyFile)하면 왕복이 같아야 합니다.
	src, err := Load(write(t, cccGood))
	if err != nil {
		t.Fatal(err)
	}
	orig := src.Infras["ccc1"]

	baseData := good + "\nsite.MR.uri_order    = uri1,uri2,uri3\nsite.DSR-B.uri_order = uri2,uri1,uri3\nsite.HPC.uri_order   =\n"
	base, err := Load(write(t, baseData))
	if err != nil {
		t.Fatal(err)
	}
	d := Draft{Infra: orig}
	if err := d.Check(base); err != nil {
		t.Fatalf("Draft.Check 실패: %v", err)
	}
	lines := strings.Join(d.Lines(), "\n")
	for _, want := range []string{
		"infra.ccc1.kind = ccc",
		"infra.ccc1.binddn = uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com",
		"infra.ccc1.bindpw = 21_Ccc{N}",
		"infra.ccc1.vip.vip1.net = 10.3.10.0/24",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("Lines 에 %q 가 없습니다:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "infra.ccc1.site.") {
		t.Errorf("CCC Lines 에 사이트 키가 들어가면 안 됩니다:\n%s", lines)
	}

	newData := d.compose(baseData, base)
	out := filepath.Join(t.TempDir(), "roundtrip.conf")
	if err := os.WriteFile(out, []byte(newData), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.verifyFile(out, newData, baseData, base); err != nil {
		t.Fatalf("verifyFile 실패: %v", err)
	}
	reloaded, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Infras["ccc1"]
	got.Templates, orig.Templates = plainMap(got.Templates), plainMap(orig.Templates)
	if !reflect.DeepEqual(got, orig) {
		t.Errorf("왕복 결과가 다릅니다:\ngot:  %+v\nwant: %+v", got, orig)
	}

	// 2. Sites 를 비워 둔 새 CCC Draft 와 새 공통 순서 저장도 왕복을 통과해야 합니다.
	blankBase := good + "\nsite.MR.uri_order =\n"
	bc, err := Load(write(t, blankBase))
	if err != nil {
		t.Fatal(err)
	}
	d2 := Draft{
		Infra: Infra{
			Name:   "ccc2",
			Kind:   KindCCC,
			DNS:    []string{"10.10.4.10"},
			NTP:    []string{"10.20.4.10"},
			URI:    map[string]string{"uri1": "ldap://10.10.4.20/", "uri2": "ldap://10.10.4.21/"},
			BindDN: "uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com",
			BindPW: "21_Ccc{N}",
		},
		Common: map[string][]string{
			"MR":    {"uri1", "uri2"},
			"DSR-B": {"uri2", "uri1"},
		},
	}
	if err := d2.Check(bc); err != nil {
		t.Fatalf("새 CCC Draft.Check 실패: %v", err)
	}
	newData2 := d2.compose(blankBase, bc)
	out2 := filepath.Join(t.TempDir(), "roundtrip2.conf")
	if err := os.WriteFile(out2, []byte(newData2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d2.verifyFile(out2, newData2, blankBase, bc); err != nil {
		t.Fatalf("새 CCC verifyFile 실패: %v", err)
	}
	reloaded2, err := Load(out2)
	if err != nil {
		t.Fatal(err)
	}
	if got2 := strings.Join(reloaded2.Infras["ccc2"].URIList("DSR-B"), " "); got2 != "ldap://10.10.4.21/ ldap://10.10.4.20/" {
		t.Errorf("DSR-B URI = %q", got2)
	}

	// 3. 잘못된 CCC Draft (전용 순서, 사이트 storage, kind 오타)는 Check 에서 막혀야 합니다.
	badOwn := d
	badOwn.Own = map[string]bool{"MR": true}
	if err := badOwn.Check(base); err == nil {
		t.Error("CCC Draft 의 전용 순서가 통과했습니다")
	}
	badSite := d
	badSite.Infra.Sites = map[string]Site{"MR": {Name: "MR", Storage: "s1"}}
	if err := badSite.Check(base); err == nil {
		t.Error("CCC Draft 의 storage 가 통과했습니다")
	}
	badKind := d2
	badKind.Infra.Kind = "cccc"
	if err := badKind.Check(bc); err == nil {
		t.Error("잘못된 kind 의 Draft 가 통과했습니다")
	}
}

func TestSampleFilesMatchAndLoad(t *testing.T) {
	a, err := os.ReadFile(filepath.Join("..", "..", "conf", "ldap_config.conf.sample"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "ldap_check", "ldap_config.conf.sample"))
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Error("conf/ldap_config.conf.sample 과 ldap_check/ldap_config.conf.sample 의 내용이 다릅니다")
	}
	if !strings.Contains(string(a), "kind") || !strings.Contains(string(a), "{N}") {
		t.Error("sample 파일에 CCC 인프라 예시가 없습니다")
	}
	if _, err := Load(filepath.Join("..", "..", "conf", "ldap_config.conf.sample")); err != nil {
		t.Fatalf("sample 파일 로드 실패: %v", err)
	}
}
