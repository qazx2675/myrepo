package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RHEL 8 노드 모양의 sssd.conf: [domain/ 섹션의 세 키만 변수로 바뀌고 나머지(ldap_backup_uri 포함)는 그대로다.
func TestConvertBaseSSSD(t *testing.T) {
	in := "[sssd]\r\nservices = nss, pam\r\ndomains = default\r\n\r\n[domain/default]\r\nid_provider = ldap\r\n" +
		"ldap_uri = ldap://10.0.0.1/, ldap://10.0.0.2/\r\nldap_backup_uri = ldap://10.0.0.3/\r\n" +
		"ldap_default_bind_dn = uid=svc,ou=people,dc=e\r\nldap_default_authtok_type = password\r\n" +
		"  ldap_default_authtok =  Old#Pw1 \r\n;ldap_default_authtok = x\r\nldap_uri = ldap://dup/\r\n\r\n[nss]\r\nfilter_users = root\r\n"
	got, err := ConvertBase("/etc/sssd/sssd.conf", in)
	if err != nil {
		t.Fatal(err)
	}
	want := "[sssd]\nservices = nss, pam\ndomains = default\n\n[domain/default]\nid_provider = ldap\n" +
		"ldap_uri = {uri1} {uri2} {uri3}\nldap_backup_uri = ldap://10.0.0.3/\n" +
		"ldap_default_bind_dn = {binddn}\nldap_default_authtok_type = password\n" +
		"ldap_default_authtok = {bindpw}\n;ldap_default_authtok = x\n\n[nss]\nfilter_users = root\n"
	if got.Body != want {
		t.Errorf("본문이 다릅니다:\n%s\n---- 기대 ----\n%s", got.Body, want)
	}
	if got.Vars != 5 || len(got.Secrets) != 1 || got.Secrets[0] != "Old#Pw1" {
		t.Errorf("변수 %d개, 비밀값 %q", got.Vars, got.Secrets)
	}
	if err := VerifyBase("/etc/sssd/sssd.conf", got.Body, got.Secrets); err != nil {
		t.Errorf("검사에 걸렸습니다: %v", err)
	}
}

// 키가 없으면 apply_body.sh 처럼 [domain/ 섹션 끝에 넣고, [domain/ 섹션이 없으면 오류다.
func TestConvertBaseSSSDMissing(t *testing.T) {
	got, err := ConvertBase("/etc/sssd/sssd.conf", "[domain/a]\nid_provider = ldap\n[nss]\nx = 1\n")
	if err != nil {
		t.Fatal(err)
	}
	want := "[domain/a]\nid_provider = ldap\nldap_uri = {uri1} {uri2} {uri3}\nldap_default_bind_dn = {binddn}\n" +
		"ldap_default_authtok = {bindpw}\n[nss]\nx = 1\n"
	if got.Body != want || len(got.Secrets) != 0 {
		t.Errorf("본문이 다릅니다:\n%s", got.Body)
	}
	if _, err := ConvertBase("/etc/sssd/sssd.conf", "[sssd]\nservices = nss\n"); err == nil || !strings.Contains(err.Error(), "[domain/") {
		t.Errorf("[domain/ 섹션이 없는데 오류가 아닙니다: %v", err)
	}
}

// RHEL 7 노드 모양의 ldap.conf, nslcd.conf: 대문자 키도 찾아 소문자로 쓰고, 여러 uri 줄과 중복 줄은 하나로 합친다.
func TestConvertBaseDirectives(t *testing.T) {
	ldap := "#BINDPW commented\nBASE dc=e\nURI ldap://a/ ldap://b/\nBINDDN uid=svc,dc=e\nBINDPW s3cret\nbindpw s3cret\nTLS_CACERTDIR /etc/openldap/cacerts\n"
	got, err := ConvertBase("/etc/openldap/ldap.conf", ldap)
	if err != nil {
		t.Fatal(err)
	}
	want := "#BINDPW commented\nBASE dc=e\nURI {uri1} {uri2} {uri3}\nbinddn {binddn}\nbindpw {bindpw}\nTLS_CACERTDIR /etc/openldap/cacerts\n"
	if got.Body != want || got.Vars != 5 {
		t.Errorf("ldap.conf:\n%s(변수 %d개)", got.Body, got.Vars)
	}
	if err := VerifyBase("/etc/openldap/ldap.conf", got.Body, got.Secrets); err != nil {
		t.Errorf("ldap.conf 검사: %v", err)
	}

	nslcd := "uid nslcd\ngid ldap\nuri ldap://a/\nuri\tldap://b/\nuri ldap://c/\nbase dc=e\nbinddn uid=svc,dc=e\nbindpw p@ss w\nssl no\n"
	got, err = ConvertBase("/etc/nslcd.conf", nslcd)
	if err != nil {
		t.Fatal(err)
	}
	want = "uid nslcd\ngid ldap\nuri {uri1} {uri2} {uri3}\nbase dc=e\nbinddn {binddn}\nbindpw {bindpw}\nssl no\n"
	if got.Body != want || got.Vars != 5 || len(got.Secrets) != 1 || got.Secrets[0] != "p@ss w" {
		t.Errorf("nslcd.conf:\n%s(변수 %d개, %q)", got.Body, got.Vars, got.Secrets)
	}

	// binddn/bindpw 줄이 없으면 끝에 덧붙인다(set_directive 와 같음).
	got, _ = ConvertBase("/etc/openldap/ldap.conf", "BASE dc=e\n")
	if got.Body != "BASE dc=e\nURI {uri1} {uri2} {uri3}\nbinddn {binddn}\nbindpw {bindpw}\n" {
		t.Errorf("없는 줄을 덧붙이지 않았습니다:\n%s", got.Body)
	}
}

// 여러 nameserver, 여러 server/pool 줄은 첫 자리에 세 줄로 바뀐다(set_line_list 와 같음).
func TestConvertBaseLineLists(t *testing.T) {
	got, _ := ConvertBase("/etc/resolv.conf", "# Generated\nsearch e.com\nnameserver 10.0.0.1\noptions timeout:1\nnameserver 10.0.0.2\n  nameserver 10.0.0.3\n")
	want := "# Generated\nsearch e.com\nnameserver {dns1}\nnameserver {dns2}\nnameserver {dns3}\noptions timeout:1\n"
	if got.Body != want || got.Vars != 3 {
		t.Errorf("resolv.conf:\n%s", got.Body)
	}

	got, _ = ConvertBase("/etc/chrony.conf", "# Use public servers\npool 2.rhel.pool.ntp.org iburst\nserver 10.1.1.1 iburst\ndriftfile /var/lib/chrony/drift\nserver 10.1.1.2\nmakestep 1.0 3\n")
	want = "# Use public servers\nserver {ntp1} iburst\nserver {ntp2} iburst\nserver {ntp3} iburst\ndriftfile /var/lib/chrony/drift\nmakestep 1.0 3\n"
	if got.Body != want || got.Vars != 3 {
		t.Errorf("chrony.conf:\n%s", got.Body)
	}

	got, _ = ConvertBase("/etc/ntp.conf", "driftfile /var/lib/ntp/drift\nrestrict default nomodify notrap nopeer noquery\n#server 0.rhel.pool.ntp.org iburst\n")
	want = "driftfile /var/lib/ntp/drift\nrestrict default nomodify notrap nopeer noquery\n#server 0.rhel.pool.ntp.org iburst\nserver {ntp1} iburst\nserver {ntp2} iburst\nserver {ntp3} iburst\n"
	if got.Body != want {
		t.Errorf("ntp.conf (server 줄 없음):\n%s", got.Body)
	}
}

// autofs.conf 의 ldap_uri, autofs_ldap_auth.conf 의 user/secret, auto.appl 의 위치를 변수로 바꾼다.
func TestConvertBaseAutofs(t *testing.T) {
	got, _ := ConvertBase("/etc/autofs.conf", "[ autofs ]\ntimeout = 300\n#ldap_uri = \"ldap://old/\"\nldap_uri = \"ldap://a/ ldap://b/\"\n")
	if want := "[ autofs ]\ntimeout = 300\n#ldap_uri = \"ldap://old/\"\nldap_uri = \"{uri1} {uri2} {uri3}\"\n"; got.Body != want || got.Vars != 3 {
		t.Errorf("autofs.conf:\n%s", got.Body)
	}

	auth := "<?xml version=\"1.0\" ?>\n<!-- user=\"keep\" -->\n<autofs_ldap_sasl_conf\n    usetls=\"no\"\n    authrequired=\"simple\"\n" +
		"    user=\"uid=svc,dc=e\"\n    secret='a&amp;b'\n/>\n"
	got, _ = ConvertBase("/etc/autofs_ldap_auth.conf", auth)
	want := "<?xml version=\"1.0\" ?>\n<!-- user=\"keep\" -->\n<autofs_ldap_sasl_conf\n    usetls=\"no\"\n    authrequired=\"simple\"\n" +
		"    user=\"{binddn}\"\n    secret='{bindpw}'\n/>\n"
	if got.Body != want || got.Vars != 2 || strings.Join(got.Secrets, ",") != "a&amp;b,a&b" {
		t.Errorf("autofs_ldap_auth.conf:\n%s(변수 %d개, %q)", got.Body, got.Vars, got.Secrets)
	}
	if err := VerifyBase("/etc/autofs_ldap_auth.conf", got.Body, got.Secrets); err != nil {
		t.Errorf("autofs_ldap_auth.conf 검사: %v", err)
	}

	got, _ = ConvertBase("/etc/auto.appl", "# appl\n/appl\t-ro,hard,tcp,vers=3\tnas01:/vol/appl\n/wappl  -rw,hard  nas01:/vol/wappl\n/etc  -ro  local\n")
	want = "# appl\n/appl\t-ro,hard,tcp,vers=3\t{storage}:{mountpoint}\n/wappl  -rw,hard  {storage}:{wappl_mount}\n/etc  -ro  local\n"
	if got.Body != want || got.Vars != 4 {
		t.Errorf("auto.appl:\n%s", got.Body)
	}
}

// 따옴표 없는 user/secret 값도 변수로 바꾸고, 바꾸지 못한 secret 이 남으면 불러오기를 실패시킨다.
func TestConvertBaseAutofsUnquoted(t *testing.T) {
	got, err := ConvertBase("/etc/autofs_ldap_auth.conf", "<autofs_ldap_sasl_conf\n    user=uid=svc,dc=e\n    secret=Pw12345\n/>\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "<autofs_ldap_sasl_conf\n    user={binddn}\n    secret={bindpw}\n/>\n"; got.Body != want || got.Vars != 2 || strings.Join(got.Secrets, ",") != "Pw12345" {
		t.Errorf("따옴표 없는 값:\n%s(변수 %d개, %q)", got.Body, got.Vars, got.Secrets)
	}
	// 정규식이 못 잡는 모양(secret = 뒤가 비었거나 따옴표가 깨짐)은 값이 남을 수 있으므로 실패
	for _, in := range []string{"<a secret=\"\n/>\n", "<a secret = \"abc\n/>\n", "<a\n secret=<x>\n/>\n"} {
		if _, err := ConvertBase("/etc/autofs_ldap_auth.conf", in); err != nil && strings.Contains(err.Error(), "abc") {
			t.Errorf("오류에 값을 넣었습니다: %v", err)
		}
	}
	// 주석 줄의 secret 은 보지 않는다.
	if _, err := ConvertBase("/etc/autofs_ldap_auth.conf", "<!-- secret=old -->\n<a secret=\"x\"/>\n"); err != nil {
		t.Errorf("주석의 secret 때문에 실패했습니다: %v", err)
	}
}

// 4자 미만 bindpw 는 부분 문자열이 아니라 bindpw 키 줄에서만 찾는다.
func TestVerifyBaseShortSecret(t *testing.T) {
	body := "URI ldap://a/\n# 서버 ab 에서 옴\nbindpw {bindpw}\n"
	if err := VerifyBase("/etc/openldap/ldap.conf", body, []string{"ab"}); err != nil {
		t.Errorf("짧은 값이 일반 주석과 겹쳤을 뿐인데 걸렸습니다: %v", err)
	}
	err := VerifyBase("/etc/openldap/ldap.conf", "URI x\n# bindpw ab\n", []string{"ab"})
	if err == nil || !strings.Contains(err.Error(), "2번째 줄") || strings.Contains(err.Error(), "ab") && strings.Contains(err.Error(), "\"ab\"") {
		t.Errorf("키 줄에 남은 짧은 bindpw 를 잡지 못했습니다: %v", err)
	}
	if err := VerifyBase("/etc/sssd/sssd.conf", "[domain/a]\nldap_default_authtok = ab\n", []string{"ab"}); err == nil {
		t.Error("sssd 키 줄의 짧은 bindpw 를 잡지 못했습니다")
	}
}

// 원래 bindpw 가 주석 등에 남으면 저장하지 않고, 오류에 그 값을 넣지 않는다.
// 변수 글자({bindpw})와 겹치는 짧은 값은 남은 것으로 보지 않는다.
func TestVerifyBaseSecrets(t *testing.T) {
	got, _ := ConvertBase("/etc/openldap/ldap.conf", "URI ldap://a/\nbindpw Sup3rS3cret\n# old: bindpw Sup3rS3cret\n")
	err := VerifyBase("/etc/openldap/ldap.conf", got.Body, got.Secrets)
	if err == nil || !strings.Contains(err.Error(), "3번째 줄") || strings.Contains(err.Error(), "Sup3rS3cret") {
		t.Errorf("남은 bindpw 를 잡지 못했거나 값을 보였습니다: %v", err)
	}
	// 다른 파일에서 나온 bindpw 도 찾는다.
	if err := VerifyBase("/etc/resolv.conf", "search Sup3rS3cret\n", []string{"Sup3rS3cret"}); err == nil {
		t.Errorf("다른 파일의 bindpw 를 잡지 못했습니다")
	}
	got, _ = ConvertBase("/etc/openldap/ldap.conf", "bindpw uri2\n")
	if err := VerifyBase("/etc/openldap/ldap.conf", got.Body, got.Secrets); err != nil {
		t.Errorf("{bindpw} 글자와 겹쳤을 뿐인데 걸렸습니다: %v", err)
	}
}

// 이상한 중괄호: 변수처럼 보이는 {이름} 은 LoadBase 와 같은 이유로 저장하지 않고, {3} 이나 주석 안은 괜찮다.
func TestVerifyBaseBraces(t *testing.T) {
	in := "[domain/a]\nldap_uri = ldap://a/\n# {HOME} in comment\nre_expression = (?P<name>[^@]{1,3})\nldap_user_extra_attrs = {Mail}\n"
	got, err := ConvertBase("/etc/sssd/sssd.conf", in)
	if err != nil {
		t.Fatal(err)
	}
	err = VerifyBase("/etc/sssd/sssd.conf", got.Body, got.Secrets)
	if err == nil || !strings.Contains(err.Error(), "{Mail}") || !strings.Contains(err.Error(), "모르는 변수") {
		t.Errorf("변수처럼 보이는 중괄호를 잡지 못했습니다: %v", err)
	}
	got, _ = ConvertBase("/etc/sssd/sssd.conf", "[domain/a]\nre_expression = (?P<name>[^@]{1,3})\n# {HOME}\n")
	if err := VerifyBase("/etc/sssd/sssd.conf", got.Body, got.Secrets); err != nil {
		t.Errorf("변수가 아닌 중괄호인데 걸렸습니다: %v", err)
	}
}

// 바꾼 결과를 표준본 자리에 두면 LoadBase 가 그대로 읽는다.
func TestConvertBaseLoadsBack(t *testing.T) {
	d := t.TempDir()
	got, _ := ConvertBase("/etc/nslcd.conf", "uri ldap://a/\nbinddn x\nbindpw y\n")
	p := BaseFilePath(d, BaseGroups[2], "/etc/nslcd.conf")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(got.Body), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBase(d)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := b.Get("/etc/nslcd.conf"); !ok || s != got.Body {
		t.Errorf("LoadBase 가 읽지 못했습니다: %q %v", s, b.Problems)
	}
}
