package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tplBase 는 인프라 두 개(n1, n2)가 있는 최소 설정입니다. 양식 시험은 이 뒤에 블록을 붙입니다.
func tplBase() string {
	var b strings.Builder
	for i, n := range []string{"n1", "n2"} {
		fmt.Fprintf(&b, "infra.%s.dns = 10.%d.1.1\ninfra.%s.ntp = 10.%d.2.1\n", n, i+1, n, i+1)
		fmt.Fprintf(&b, "infra.%s.uri1 = ldap://10.%d.0.1/\n", n, i+1)
		fmt.Fprintf(&b, "infra.%s.binddn = uid=svc,dc=e\ninfra.%s.bindpw = CHANGE_ME\n", n, n)
		fmt.Fprintf(&b, "infra.%s.site.MR.uri_order = uri1\n", n)
		fmt.Fprintf(&b, "infra.%s.site.MR.storage = st\ninfra.%s.site.MR.mountpoint = /appl\n", n, n)
	}
	return b.String()
}

func loadText(t *testing.T, text string) (*Config, string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.conf")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	return c, p, err
}

// 블록 안의 내용은 글자 그대로(주석·빈 줄·들여쓰기·끝 공백 포함) 남고, 설정으로 읽히지 않는다.
func TestTemplateBodyIsExactAndNotSettings(t *testing.T) {
	body := "# 주석 {모름} {unknown}\n\n  infra.n1.bindpw = FROM_TEMPLATE  \n\tinfra.ghost.dns = 1.1.1.1\ndefault_site = X\n# @template /etc/x\nno equals line\n"
	for _, eol := range []string{"\n", "\r\n"} {
		text := tplBase() + "  @template\t/etc/ntp.conf\n" + body + "\t@end \nbinddn_suffix = ou=after\n"
		c, _, err := loadText(t, strings.ReplaceAll(text, "\n", eol))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Infras["n1"].Templates["/etc/ntp.conf"].Body; got != body {
			t.Errorf("본문이 다릅니다:\n%q\n%q", got, body)
		}
		if len(c.Infras) != 2 || c.Infras["n1"].BindPW != "CHANGE_ME" || c.DefaultSite != "" {
			t.Errorf("블록 안의 줄이 설정으로 읽혔습니다: %v %q", c.InfraNames(), c.DefaultSite)
		}
		if c.BindDNSuffix != "ou=after" {
			t.Errorf("블록 뒤의 설정을 읽지 못했습니다: %q", c.BindDNSuffix)
		}
	}
}

// 64KB 가 넘는 한 줄도 읽는다.
func TestTemplateLongLine(t *testing.T) {
	long := strings.Repeat("x", 200*1024)
	c, _, err := loadText(t, tplBase()+"@template /etc/ntp.conf\n"+long+"\n@end")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Infras["n1"].Templates["/etc/ntp.conf"].Body; got != long+"\n" {
		t.Errorf("긴 줄이 잘렸습니다: %d", len(got))
	}
}

// 인프라 전용 → 공통 순서로 고르고, 다른 인프라에는 전용 양식을 쓰지 않는다 (T-02).
// 전용 양식이 공통 양식보다 먼저 적혀 있어도 같다.
func TestTemplateScope(t *testing.T) {
	c, _, err := loadText(t, tplBase()+
		"@template /etc/resolv.conf infra=n1\nown\n@end\n"+
		"@template /etc/resolv.conf\ncommon\n@end\n"+
		"@template /etc/ntp.conf infra=n2\nown2\n@end\n")
	if err != nil {
		t.Fatal(err)
	}
	n1, n2 := c.Infras["n1"].Templates, c.Infras["n2"].Templates
	if n1["/etc/resolv.conf"].Body != "own\n" || n2["/etc/resolv.conf"].Body != "common\n" {
		t.Errorf("범위가 다릅니다: n1=%q n2=%q", n1["/etc/resolv.conf"].Body, n2["/etc/resolv.conf"].Body)
	}
	if _, ok := n1["/etc/ntp.conf"]; ok || n2["/etc/ntp.conf"].Body != "own2\n" {
		t.Errorf("n2 전용 ntp 양식의 범위가 다릅니다")
	}
}

// 오류마다 파일명과 줄 번호를 알려준다 (T-05).
func TestTemplateErrors(t *testing.T) {
	base := strings.Count(tplBase(), "\n")
	for name, tc := range map[string]struct {
		text string
		line int // 블록 부분에서의 줄 번호
		want string
	}{
		"모르는 변수":        {"@template /etc/ntp.conf\n# x\nserver {ntp4}\n@end\n", 3, "{ntp4}"},
		"대문자 변수":        {"@template /etc/ntp.conf\nserver {NTP1}\n@end\n", 2, "{NTP1}"},
		"공백이 든 변수":      {"@template /etc/ntp.conf\nserver { ntp1 }\n@end\n", 2, "{ ntp1 }"},
		"닫지 않음(끝)":      {"\n@template /etc/ntp.conf\nx\n", 2, "닫히지"},
		"닫지 않음(다음 블록)":  {"@template /etc/ntp.conf\nx\n@template /etc/resolv.conf\ny\n@end\n", 1, "닫히지"},
		"중복(공통)":        {"@template /etc/ntp.conf\nx\n@end\n@template /etc/ntp.conf\ny\n@end\n", 4, "중복"},
		"중복(전용)":        {"@template /etc/ntp.conf infra=n1\nx\n@end\n@template /etc/ntp.conf infra=n1\ny\n@end\n", 4, "중복"},
		"없는 인프라":        {"\n\n@template /etc/ntp.conf infra=nope\nx\n@end\n", 3, "nope"},
		"sudo-ldap":     {"@template /etc/sudo-ldap.conf\nx\n@end\n", 1, "/etc/sudo-ldap.conf"},
		"관리하지 않는 파일":    {"@template /etc/passwd\nx\n@end\n", 1, "/etc/passwd"},
		"경로 없음":         {"@template\nx\n@end\n", 1, "경로"},
		"잘못된 옵션":        {"@template /etc/ntp.conf site=MR\nx\n@end\n", 1, "형식"},
		"빈 인프라 이름":      {"@template /etc/ntp.conf infra=\nx\n@end\n", 1, "형식"},
		"옵션이 많음":        {"@template /etc/ntp.conf infra=n1 x\nx\n@end\n", 1, "형식"},
		"BINDDN":        {"@template /etc/openldap/ldap.conf\nURI {uri1}\nBINDDN {binddn}\n@end\n", 3, "BINDDN"},
		"Bindpw":        {"@template /etc/openldap/ldap.conf\n  Bindpw\t{bindpw}\n@end\n", 2, "Bindpw"},
		"짝 없는 @end":     {"@end\n", 1, "@end"},
		"모르는 지시어":       {"@Template /etc/ntp.conf infra=n1\n", 1, "지시어"},
		"블록 밖으로 나온 줄":   {"x\nbindpw SECRET_LITERAL\n", 2, "'='"},
		"값이 설정처럼 보이는 줄": {"@template /etc/ntp.conf\na={bad}\n@end\n", 2, "{bad}"},
		"키 없는 {bindpw}": {"@template /etc/nslcd.conf\nx {bindpw}\n@end\n", 2, "{bindpw}"},
		"키 앞의 {bindpw}": {"@template /etc/nslcd.conf\n{bindpw} bindpw\n@end\n", 2, "{bindpw}"},
		"autofs 따옴표 밖":  {"@template /etc/autofs_ldap_auth.conf\n<c secret={bindpw}/>\n@end\n", 2, "따옴표"},
	} {
		_, p, err := loadText(t, tplBase()+tc.text)
		if err == nil {
			t.Errorf("%s: 오류가 나지 않았습니다", name)
			continue
		}
		pos := fmt.Sprintf("%s:%d: ", p, base+tc.line)
		found := false
		for _, l := range strings.Split(err.Error(), "\n") {
			found = found || (strings.HasPrefix(l, pos) && strings.Contains(l, tc.want))
		}
		if !found {
			t.Errorf("%s: %q 로 시작하고 %q 가 든 줄이 없습니다:\n%v", name, pos, tc.want, err)
		}
		if strings.Contains(err.Error(), "SECRET_LITERAL") {
			t.Errorf("%s: 오류에 줄 내용(비밀번호)이 보입니다: %v", name, err)
		}
	}
}

// 오류가 여러 개면 줄 번호 순서로 모두 알려준다. 블록이 설정을 삼켜 인프라가 없어져도 원인을 알려준다.
func TestTemplateErrorsAllReported(t *testing.T) {
	_, p, err := loadText(t, tplBase()+
		"@template /etc/ntp.conf infra=nope\n{bad1}\n@end\n@template /etc/sudo-ldap.conf\n{bad2}\n@end\n")
	if err == nil {
		t.Fatal("오류가 나지 않았습니다")
	}
	base := strings.Count(tplBase(), "\n")
	lines := strings.Split(err.Error(), "\n")
	if len(lines) != 4 {
		t.Fatalf("오류가 4개여야 합니다:\n%v", err)
	}
	for i, n := range []int{1, 2, 4, 5} {
		if !strings.HasPrefix(lines[i], fmt.Sprintf("%s:%d: ", p, base+n)) {
			t.Errorf("%d번째 오류의 줄 번호가 다릅니다: %s", i+1, lines[i])
		}
	}

	_, p, err = loadText(t, "@template /etc/ntp.conf\n"+tplBase())
	if err == nil || !strings.HasPrefix(err.Error(), p+":1: ") {
		t.Errorf("닫지 않은 블록이 설정을 삼킨 경우의 안내가 다릅니다: %v", err)
	}
}

// {bindpw} 는 mask_secrets 가 항상 가리는 자리(같은 줄의 비밀번호 키 뒤, autofs_ldap_auth.conf 는 따옴표 안)에만 쓸 수 있다 (T-05).
func TestTemplateBindpwPlacement(t *testing.T) {
	for _, tc := range []struct {
		path, line string
		ok         bool
	}{
		{"/etc/openldap/ldap.conf", "bindpw {bindpw}", true},
		{"/etc/nslcd.conf", "  BindPW\t{bindpw}  ", true}, // 키 대소문자는 가리는 쪽도 구분하지 않는다
		{"/etc/nslcd.conf", "bindpw {bindpw}", true},
		{"/etc/nslcd.conf", "rootpwmodpw {bindpw}", true},
		{"/etc/nslcd.conf", "bindpw {bindpw} {bindpw}", true},
		{"/etc/nslcd.conf", "bindpw {binddn} {bindpw}", true},
		{"/etc/nslcd.conf", "uri {uri1} # bindpw {bindpw}", true}, // 줄 안의 키 뒤는 모두 가려진다
		{"/etc/sssd/sssd.conf", "ldap_default_authtok = {bindpw}", true},
		{"/etc/sssd/sssd.conf", "ldap_default_authtok={bindpw}", true},
		{"/etc/ntp.conf", "crypto pw {bindpw}", true},
		{"/etc/auto.appl", "/x -fstype=cifs,password={bindpw} ://s/x", true},
		{"/etc/auto.appl", "/x -fstype=cifs,passwd={bindpw} ://s/x", true}, // passwd 는 바로 뒤에 = 나 : 가 오면 키
		{"/etc/resolv.conf", "# {bindpw}", true},                           // 주석은 변수를 바꾸지 않으므로 검사하지 않는다
		{"/etc/autofs_ldap_auth.conf", `<c user="{binddn}" secret="{bindpw}"/>`, true},
		{"/etc/autofs_ldap_auth.conf", `<c secret='{bindpw}' encoded_secret="{bindpw}"/>`, true},
		{"/etc/autofs_ldap_auth.conf", `<c secret="{bindpw}`, true}, // 닫는 따옴표가 다음 줄에 있어도 값 안이다

		{"/etc/nslcd.conf", "x {bindpw}", false},
		{"/etc/nslcd.conf", "{bindpw}", false},
		{"/etc/nslcd.conf", "{binddn} {bindpw}", false},
		{"/etc/nslcd.conf", "{bindpw} bindpw", false},
		{"/etc/nslcd.conf", "bindpw{bindpw}", false}, // 키 이름이 값과 붙어 다른 이름이 된다
		{"/etc/nslcd.conf", "bindpw {dns1} x {bindpw} {bindpw}", true},
		{"/etc/nslcd.conf", "{bindpw} bindpw {bindpw}", false}, // 하나라도 가려지지 않는 자리면 안 된다
		{"/etc/sssd/sssd.conf", "ldap_default_bind_dn = {bindpw}", false},
		{"/etc/autofs_ldap_auth.conf", `<c secret={bindpw}/>`, false},
		{"/etc/autofs_ldap_auth.conf", `<c user="{bindpw}" secret="x"/>`, false},
		{"/etc/autofs_ldap_auth.conf", `<c secret="x" id="{bindpw}"/>`, false},
		{"/etc/autofs_ldap_auth.conf", `{bindpw}`, false},
		{"/etc/autofs_ldap_auth.conf", `<c secret="x"{bindpw}/>`, false},
	} {
		got := checkTemplateLine(tc.path, tc.line)
		if (got == "") != tc.ok {
			t.Errorf("%s %q: 허용=%v 인데 결과 %q", tc.path, tc.line, tc.ok, got)
		}
	}
}

// SecretKeyEnd 는 lib_common.sh 의 key_end 와 같은 자리를 돌려준다(같은 줄을 awk 와 비교하는 시험은 render 패키지에 있다).
func TestSecretKeyEnd(t *testing.T) {
	for line, want := range map[string]int{
		"bindpw x":                 6,
		"  BINDPW x":               8,
		"ldap_default_authtok = x": 20,
		"rootpwmodpw x":            11,
		"a b password=1 secret=2":  12,
		"passwd = x":               6,
		"passwd x":                 0,
		"map passwd uid x":         0,
		"chpass_provider = ldap":   0,
		"mypass2 x":                7,
		"keyfile /etc/chrony.keys": 0,
		"":                         0,
		"x\ty_secret_token9":       17,
		"\xed\x95\x9c pw":          6,
		"auth_header_value: v":     17,
		"pwx bindpw":               10,
	} {
		if got := SecretKeyEnd(line); got != want {
			t.Errorf("SecretKeyEnd(%q) = %d, 기대 %d", line, got, want)
		}
	}
}

// 변수가 아닌 중괄호와 주석 안의 변수는 오류가 아니다. 다른 파일의 대문자 BINDDN 도 허용한다.
func TestTemplateAllowed(t *testing.T) {
	_, _, err := loadText(t, tplBase()+
		"@template /etc/nslcd.conf\nBINDDN x\nmap shadow a \"${shadowLastChange:--1}\"\nre [0-9]{3} x{1,3} {} \n# {nope}\n@end\n"+
		"@template /etc/openldap/ldap.conf\n# BINDDN old\nbinddn {binddn}\n@end\n"+
		"@template /etc/sssd/sssd.conf\n; {nope}\n@end\n"+
		"@template /etc/autofs_ldap_auth.conf\n<!-- {nope} -->\n@end\n")
	if err != nil {
		t.Error(err)
	}
}
