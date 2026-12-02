package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.conf")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const good = `
s4.enabled  = true
s4.prefix   = s4
s4.services = nslcd,ntp

infra.zxcv.dns    = 10.10.1.10, 10.10.1.11
infra.zxcv.ntp    = 10.20.1.10
infra.zxcv.uri1   = ldap://a/
infra.zxcv.uri2   = ldap://b/
infra.zxcv.uri3   = NONE
infra.zxcv.binddn = uid=x,dc=e,dc=c
infra.zxcv.bindpw = pw

infra.zxcv.site.a1.uri_order  = uri1,uri2,uri3
infra.zxcv.site.a1.storage    = s1
infra.zxcv.site.a1.mountpoint = /appl1
infra.zxcv.site.a2.uri_order  = uri2,uri1,uri3
infra.zxcv.site.a2.storage    = s2
infra.zxcv.site.a2.mountpoint = /appl2
`

func TestLoadGood(t *testing.T) {
	c, err := Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["zxcv"]
	if len(in.DNS) != 2 || in.DNS[1] != "10.10.1.11" {
		t.Errorf("DNS 파싱 실패: %v", in.DNS)
	}
	if !c.S4.Enabled || c.S4.Prefix != "s4" {
		t.Errorf("s4 규칙 파싱 실패: %+v", c.S4)
	}
	if len(in.Sites) != 2 {
		t.Errorf("사이트 개수 %d", len(in.Sites))
	}
}

func TestDefaultSiteParsed(t *testing.T) {
	c, err := Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultSite != "" {
		t.Errorf("default_site 미지정 시 빈 문자열이어야 합니다: %q", c.DefaultSite)
	}
	c, err = Load(write(t, good+"\ndefault_site = a1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultSite != "a1" {
		t.Errorf("default_site = a1 이 파싱되지 않았습니다: %q", c.DefaultSite)
	}
}

// uri3 = NONE 이면 URI 목록에서 빠져야 합니다.
func TestURIListSkipsNONE(t *testing.T) {
	c, err := Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["zxcv"]
	got := strings.Join(in.URIList("a1"), " ")
	if got != "ldap://a/ ldap://b/" {
		t.Errorf("a1 URI = %q", got)
	}
	got = strings.Join(in.URIList("a2"), " ")
	if got != "ldap://b/ ldap://a/" {
		t.Errorf("a2 URI = %q", got)
	}
}

// storage 는 사이트 판별 키라서 인프라 안에서 중복되면 안 됩니다.
func TestDuplicateStorageRejected(t *testing.T) {
	body := strings.Replace(good, "infra.zxcv.site.a2.storage    = s2",
		"infra.zxcv.site.a2.storage    = s1", 1)
	_, err := Load(write(t, body))
	if err == nil {
		t.Fatal("중복 storage 인데 오류가 나지 않았습니다")
	}
	if !strings.Contains(err.Error(), "중복") {
		t.Errorf("예상과 다른 오류: %v", err)
	}
}

func TestMissingKeyRejected(t *testing.T) {
	for _, drop := range []string{
		"infra.zxcv.bindpw = pw",
		"infra.zxcv.dns    = 10.10.1.10, 10.10.1.11",
		"infra.zxcv.site.a1.mountpoint = /appl1",
	} {
		body := strings.Replace(good, drop, "", 1)
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%q 가 없는데 오류가 나지 않았습니다", drop)
		}
	}
}

// uri_order 가 정의되지 않은 URI 키를 가리키면 잡아야 합니다.
func TestUnknownURIKeyRejected(t *testing.T) {
	body := strings.Replace(good, "infra.zxcv.site.a1.uri_order  = uri1,uri2,uri3",
		"infra.zxcv.site.a1.uri_order  = uri1,uri9", 1)
	if _, err := Load(write(t, body)); err == nil {
		t.Fatal("정의되지 않은 uri9 인데 오류가 나지 않았습니다")
	}
}

func TestBadLineRejected(t *testing.T) {
	if _, err := Load(write(t, good+"\n이건등호가없는줄\n")); err == nil {
		t.Fatal("'=' 없는 줄인데 오류가 나지 않았습니다")
	}
}

// 인프라에 순서를 적지 않은 사이트 둘(MR, DSR-B)을 가진 새 인프라 하나.
const newInfra = `
infra.new1.dns    = 10.0.1.1, 10.0.1.2, 10.0.1.3
infra.new1.ntp    = 10.0.2.1
infra.new1.uri1   = ldap://a/
infra.new1.uri2   = ldap://b/
infra.new1.uri3   = ldap://c/
infra.new1.binddn = uid=x,dc=e,dc=c
infra.new1.bindpw = pw
infra.new1.site.MR.storage      = s-mr
infra.new1.site.MR.mountpoint   = /appl_mr
infra.new1.site.DSR-B.storage    = s-dsrb
infra.new1.site.DSR-B.mountpoint = /appl_dsrb
`

// 공통 순서만 있으면 사이트마다 그 순서가 적용된다 (C-04, C-05).
func TestCommonOrderApplied(t *testing.T) {
	body := newInfra + `
site.MR.uri_order    = uri2,uri1,uri3
site.DSR-B.uri_order = uri3,uri1,uri2
site.HPC.uri_order   =
`
	c, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["new1"]
	if err := in.Ready(); err != nil {
		t.Fatalf("순서가 모두 있는데 Ready 오류: %v", err)
	}
	if got := strings.Join(in.URIList("MR"), " "); got != "ldap://b/ ldap://a/ ldap://c/" {
		t.Errorf("MR URI = %q", got)
	}
	if got := strings.Join(in.URIList("DSR-B"), " "); got != "ldap://c/ ldap://a/ ldap://b/" {
		t.Errorf("DSR-B URI = %q", got)
	}
	if _, ok := c.SiteOrders["HPC"]; ok {
		t.Error("값이 빈 공통 순서가 SiteOrders 에 들어갔습니다")
	}
}

// 인프라에 직접 적은 순서가 공통 순서보다 먼저다. 일부만 적은 기존 순서도 허용한다 (C-05).
func TestInfraOrderBeatsCommon(t *testing.T) {
	body := newInfra + `
infra.new1.site.MR.uri_order = uri3,uri1
site.MR.uri_order    = uri1,uri2,uri3
site.DSR-B.uri_order = uri2,uri1,uri3
`
	c, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["new1"]
	if got := strings.Join(in.URIList("MR"), " "); got != "ldap://c/ ldap://a/" {
		t.Errorf("전용 순서가 먼저여야 합니다: %q", got)
	}
	if got := strings.Join(in.URIList("DSR-B"), " "); got != "ldap://b/ ldap://a/ ldap://c/" {
		t.Errorf("DSR-B 는 공통 순서여야 합니다: %q", got)
	}
}

// 쓸 수 있는 순서가 없는 인프라는 읽기는 통과하고, 그 인프라를 쓰려 할 때만 막힌다 (C-05).
func TestMissingOrderDoesNotBlockOtherInfras(t *testing.T) {
	body := good + newInfra // zxcv 는 완전하고 new1 은 순서가 없다
	c, err := Load(write(t, body))
	if err != nil {
		t.Fatalf("순서 없는 인프라 때문에 읽기가 실패했습니다: %v", err)
	}
	if err := c.Infras["zxcv"].Ready(); err != nil {
		t.Errorf("zxcv 는 쓸 수 있어야 합니다: %v", err)
	}
	err = c.Infras["new1"].Ready()
	if err == nil {
		t.Fatal("순서가 없는 new1 인데 Ready 가 통과했습니다")
	}
	for _, want := range []string{"infra.new1.site.MR.uri_order", "site.MR.uri_order", "site.DSR-B.uri_order"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("오류에 %q 가 없습니다: %v", want, err)
		}
	}
}

// 공통 순서는 값이 있는 URI 를 빼면 안 된다. NONE 이나 정의되지 않은 URI 는 빼도 된다.
func TestCommonOrderMustCoverValuedURIs(t *testing.T) {
	body := newInfra + `
site.MR.uri_order    = uri1,uri2
site.DSR-B.uri_order = uri1,uri2,uri3
`
	c, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Infras["new1"].Ready()
	if err == nil || !strings.Contains(err.Error(), "site.MR.uri_order") || !strings.Contains(err.Error(), "uri3") {
		t.Errorf("uri3 이 빠진 MR 순서를 잡지 못했습니다: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "DSR-B") {
		t.Errorf("완전한 DSR-B 순서가 문제로 보고됐습니다: %v", err)
	}

	// uri3 = NONE 이면 순서에서 빠져도 되고, 순서에 있어도 적용 목록에서는 빠진다.
	none := strings.Replace(newInfra, "infra.new1.uri3   = ldap://c/", "infra.new1.uri3   = NONE", 1)
	c, err = Load(write(t, none+"\nsite.MR.uri_order = uri1,uri2\nsite.DSR-B.uri_order = uri2,uri1,uri3\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["new1"]
	if err := in.Ready(); err != nil {
		t.Fatalf("uri3 이 NONE 인데 Ready 오류: %v", err)
	}
	if got := strings.Join(in.URIList("MR"), " "); got != "ldap://a/ ldap://b/" {
		t.Errorf("MR (uri3 NONE) = %q", got)
	}
	if got := strings.Join(in.URIList("DSR-B"), " "); got != "ldap://b/ ldap://a/" {
		t.Errorf("DSR-B (uri3 NONE) = %q", got)
	}

	// uri3 을 아예 정의하지 않은 인프라도 같다 (uri3 은 선택).
	undef := strings.Replace(newInfra, "infra.new1.uri3   = ldap://c/\n", "", 1)
	c, err = Load(write(t, undef+"\nsite.MR.uri_order = uri1,uri2,uri3\nsite.DSR-B.uri_order = uri1,uri2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Infras["new1"].Ready(); err != nil {
		t.Errorf("uri3 미정의 인프라인데 Ready 오류: %v", err)
	}
}

// 공통 순서의 문법 오류(중복, uri1~uri3 이 아닌 이름)는 읽기를 멈춘다.
func TestBadCommonOrderRejected(t *testing.T) {
	for _, bad := range []string{"uri1,uri1,uri2", "uri1,uri9", "ldap://a/"} {
		if _, err := Load(write(t, newInfra+"\nsite.MR.uri_order = "+bad+"\n")); err == nil {
			t.Errorf("잘못된 공통 순서 %q 가 통과했습니다", bad)
		}
	}
	// 인프라 전용 순서도 같은 URI 를 두 번 쓸 수 없다.
	body := newInfra + "\ninfra.new1.site.MR.uri_order = uri1,uri1\n"
	if _, err := Load(write(t, body)); err == nil {
		t.Error("전용 순서의 중복이 통과했습니다")
	}
}

func TestBindDNSuffix(t *testing.T) {
	c, err := Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if c.BindDNSuffix != "ou=user,ou=system,dc=example,dc=com" {
		t.Errorf("기본 binddn_suffix = %q", c.BindDNSuffix)
	}
	c, err = Load(write(t, good+"\nbinddn_suffix = ou=people,dc=x,dc=y\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.BindDNSuffix != "ou=people,dc=x,dc=y" {
		t.Errorf("지정한 binddn_suffix = %q", c.BindDNSuffix)
	}
}

// 기본 사이트 우선순위: -default-site → 인프라별 → 공통 (C-07).
func TestDefaultSiteFor(t *testing.T) {
	c, err := Load(write(t, good+"\ndefault_site = a2\ninfra.zxcv.default_site = a3\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := c.Infras["zxcv"]
	if got := c.DefaultSiteFor(in, "a4"); got != "a4" {
		t.Errorf("옵션이 먼저여야 합니다: %q", got)
	}
	if got := c.DefaultSiteFor(in, ""); got != "a3" {
		t.Errorf("인프라별이 공통보다 먼저여야 합니다: %q", got)
	}
	c, err = Load(write(t, good+"\ndefault_site = a2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.DefaultSiteFor(c.Infras["zxcv"], ""); got != "a2" {
		t.Errorf("공통 default_site 를 써야 합니다: %q", got)
	}
	c, err = Load(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.DefaultSiteFor(c.Infras["zxcv"], ""); got != "" {
		t.Errorf("어디에도 없으면 빈 문자열이어야 합니다: %q", got)
	}
}

// DNS 와 NTP 는 1~3개.
func TestDNSNTPCount(t *testing.T) {
	if _, err := Load(write(t, newInfra+"\nsite.MR.uri_order = uri1,uri2,uri3\n")); err != nil {
		t.Errorf("DNS 3개는 허용되어야 합니다: %v", err)
	}
	for _, r := range [][2]string{
		{"infra.new1.dns    = 10.0.1.1, 10.0.1.2, 10.0.1.3", "infra.new1.dns    = 10.0.1.1, 10.0.1.2, 10.0.1.3, 10.0.1.4"},
		{"infra.new1.ntp    = 10.0.2.1", "infra.new1.ntp    = 10.0.2.1, 10.0.2.2, 10.0.2.3, 10.0.2.4"},
	} {
		if _, err := Load(write(t, strings.Replace(newInfra, r[0], r[1], 1))); err == nil {
			t.Errorf("4개 값 %q 이 통과했습니다", r[1])
		}
	}
}
