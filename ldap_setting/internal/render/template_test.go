package render

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ldap-automation/internal/config"
)

func vals() Values {
	return Values{
		URIs: []string{"ldap://b/", "ldap://a/", "ldap://c/"}, BindDN: "uid=x,dc=e", BindPW: "pw",
		DNS: []string{"d1", "d2", "d3"}, NTP: []string{"n1", "n2", "n3"},
		Storage: "st", Mountpoint: "/appl", WapplMount: "/wappl",
	}
}

func rendered(t *testing.T, path, body string, v Values) string {
	t.Helper()
	s, err := RenderTemplate(config.Template{Path: path, Body: body, File: "c.conf", Line: 10}, v)
	if err != nil {
		t.Fatalf("%q: %v", body, err)
	}
	return s
}

// 빈 값 처리 규칙 (T-03, T-04)
func TestRenderEmptyValues(t *testing.T) {
	two := vals()
	two.URIs, two.DNS, two.NTP, two.WapplMount = two.URIs[:2], two.DNS[:2], two.NTP[:1], ""

	for _, tc := range []struct{ body, full, short string }{
		{"URI {uri1} {uri2} {uri3}\n", "URI ldap://b/ ldap://a/ ldap://c/\n", "URI ldap://b/ ldap://a/\n"},
		{"u = {uri1},{uri2},{uri3}\n", "u = ldap://b/,ldap://a/,ldap://c/\n", "u = ldap://b/,ldap://a/\n"},
		{"u = {uri1}, {uri2}, {uri3}\n", "u = ldap://b/, ldap://a/, ldap://c/\n", "u = ldap://b/, ldap://a/\n"},
		{"u = \"{uri1} \t, {uri2} ,\t{uri3}\"\n", "u = \"ldap://b/ \t, ldap://a/ ,\tldap://c/\"\n", "u = \"ldap://b/ \t, ldap://a/\"\n"},
		{"nameserver {dns3}\n", "nameserver d3\n", ""},
		{"x\nserver {ntp2} iburst\nserver {ntp3} iburst\ny\n", "x\nserver n2 iburst\nserver n3 iburst\ny\n", "x\ny\n"},
		{"s {ntp1} {ntp2} {ntp3} iburst\n", "s n1 n2 n3 iburst\n", "s n1 iburst\n"},
		{"/wappl {storage}:{wappl_mount}\n", "/wappl st:/wappl\n", ""},
		{"/wappl {wappl_mount} {storage} {uri3}\n", "/wappl /wappl st ldap://c/\n", ""},
		{"/appl {storage}:{mountpoint}\n", "/appl st:/appl\n", "/appl st:/appl\n"},
		{"# {dns3} {nope}\n\n  x , \n", "# {dns3} {nope}\n\n  x , \n", "# {dns3} {nope}\n\n  x , \n"},
	} {
		// 줄이 모두 빠지는 경우도 볼 수 있게 고정된 줄을 하나 붙입니다.
		if got := rendered(t, "/etc/ntp.conf", tc.body+"keep\n", vals()); got != tc.full+"keep\n" {
			t.Errorf("값 있음 %q: %q", tc.body, got)
		}
		if got := rendered(t, "/etc/ntp.conf", tc.body+"keep\n", two); got != tc.short+"keep\n" {
			t.Errorf("값 없음 %q: %q", tc.body, got)
		}
	}
}

// 변수는 한 번만 바꾸고, 빈 값을 지울 때 넣은 값의 글자는 지우지 않는다.
func TestRenderSinglePass(t *testing.T) {
	v := vals()
	v.BindPW, v.DNS = "{dns1}{bindpw},  ", []string{"{uri1}"}
	if got := rendered(t, "/etc/nslcd.conf", "bindpw {bindpw}{dns2}{dns3}\nd {dns1}\n", v); got != "bindpw {dns1}{bindpw},  \nd {uri1}\n" {
		t.Errorf("%q", got)
	}
}

// autofs_ldap_auth.conf 에만 XML 형식으로 넣고, XML 로 읽으면 원래 값이 나온다. XML 주석은 그대로 둔다.
func TestRenderXML(t *testing.T) {
	v := vals()
	v.BindPW, v.BindDN = "a&b<c>d\"e'f&lt;", "uid=x&y"
	body := "<!-- {bindpw} & -->\n<c user=\"{binddn}\" secret=\"{bindpw}\"/>\n"
	got := rendered(t, "/etc/autofs_ldap_auth.conf", body, v)
	if !strings.HasPrefix(got, "<!-- {bindpw} & -->\n") {
		t.Errorf("XML 주석이 바뀌었습니다: %q", got)
	}
	var out struct {
		User   string `xml:"user,attr"`
		Secret string `xml:"secret,attr"`
	}
	if err := xml.Unmarshal([]byte(got), &out); err != nil {
		t.Fatal(err)
	}
	if out.User != v.BindDN || out.Secret != v.BindPW {
		t.Errorf("XML 값이 다릅니다: %+v", out)
	}
	if got := rendered(t, "/etc/nslcd.conf", "bindpw {bindpw}\n", v); got != "bindpw "+v.BindPW+"\n" {
		t.Errorf("다른 파일은 원문이어야 합니다: %q", got)
	}
}

// 완성한 내용이 비면 노드를 건드리기 전에 파일명과 줄 번호를 알리고 멈춘다.
func TestRenderEmptyResult(t *testing.T) {
	for _, body := range []string{"", "nameserver {dns3}\n"} {
		v := vals()
		v.DNS = v.DNS[:1]
		_, err := RenderTemplate(config.Template{Path: "/etc/resolv.conf", Body: body, File: "c.conf", Line: 10}, v)
		if err == nil || !strings.HasPrefix(err.Error(), "c.conf:10: ") {
			t.Errorf("%q: %v", body, err)
		}
	}
}

// RenderTemplates 는 URI 최종 순서를 쓰고, in 의 DNS/NTP 를 바꿔 넘기면 그 값을 쓴다(VIP 묶음용).
func TestRenderTemplatesValues(t *testing.T) {
	in := infra()
	in.Sites["a1"] = config.Site{Name: "a1", URIOrder: []string{"uri3", "uri2", "uri1"}, Storage: "s1", Mountpoint: "/appl1"}
	in.Templates = map[string]config.Template{
		"/etc/ntp.conf":    {Path: "/etc/ntp.conf", Body: "server {ntp1}\n"},
		"/etc/resolv.conf": {Path: "/etc/resolv.conf", Body: "n {dns1} {dns2}\n{uri1} {uri2} {uri3}\n"},
	}
	in.DNS, in.NTP = []string{"v1", "v2"}, []string{"t1"}
	got, err := RenderTemplates(in, "a1")
	if err != nil {
		t.Fatal(err)
	}
	want := []File{{"/etc/resolv.conf", "n v1 v2\nldap://b/ ldap://a/\n"}, {"/etc/ntp.conf", "server t1\n"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("%+v", got)
	}
}

// runApply 는 apply 스크립트를 fixture 에 실행합니다.
func runApply(t *testing.T, root, script string, env ...string) string {
	t.Helper()
	cmd := exec.Command("bash")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(append(os.Environ(), "ROOT="+root), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	return string(out)
}

// 양식 내용은 어떤 바이트가 있어도 그대로 노드에 들어간다.
func TestTemplateByteExactOnNode(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	var all strings.Builder
	for i := 0; i < 256; i++ {
		if i != '\n' {
			all.WriteByte(byte(i))
		}
	}
	body := all.String() + "\n'\"`$(id)\\ \\n %s ${HOME:-x} $HOME !! EOF\n\n\n"
	root := t.TempDir()
	for name, text := range map[string]string{
		"etc/redhat-release":     "Rocky Linux release 8.10\n",
		"etc/autofs.conf":        "[ autofs ]\n",
		"etc/sssd/sssd.conf":     "[domain/x]\n",
		"etc/openldap/ldap.conf": "URI x\n",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in := infra()
	in.Templates = map[string]config.Template{"/etc/resolv.conf": {Path: "/etc/resolv.conf", Body: body}}
	s, err := ApplyScript(in, config.S4Rule{}, "a1", false)
	if err != nil {
		t.Fatal(err)
	}
	runApply(t, root, s)
	got, err := os.ReadFile(filepath.Join(root, "etc/resolv.conf"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Errorf("내용이 다릅니다:\n%q\n%q", got, body)
	}
}

// maskFile 은 lib_common.sh 의 mask_secrets 를 실행합니다.
func maskFile(t *testing.T, path, pw, text string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("set -u\n")
	if pw != "" {
		writeVar(&b, "BINDPW", pw)
	}
	b.WriteString(libCommon + "\nmask_secrets '" + path + "' '" + f + "'\n")
	return runApply(t, "", b.String())
}

// 비밀번호만 다르면 그 사실만, diff 를 실행할 수 없으면 실패했다고 알린다. 어느 쪽도 원문을 보내지 않는다.
func TestShowDiffNoLeak(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	dir := t.TempDir()
	cur, next := filepath.Join(dir, "cur"), filepath.Join(dir, "new")
	for p, s := range map[string]string{cur: "bindpw 0LDpw\n", next: "bindpw N3Wpw\n"} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for want, pre := range map[string]string{
		"가려진 값":            "",
		"표시하지 못했습니다 (diff": "diff() { return 127; }\n",
		"표시하지 못했습니다":       "awk() { return 2; }\n",
	} {
		out := runApply(t, "", "set -u\n"+libCommon+"\n"+pre+"show_diff /etc/nslcd.conf '"+cur+"' '"+next+"' TDIFF\n")
		if !strings.HasPrefix(out, "TDIFF|") || !strings.Contains(out, want) || strings.Contains(out, "pw\n") {
			t.Errorf("%q: %q", want, out)
		}
	}
}

// 관리하는 파일이 쓰는 모든 키 형식의 비밀번호(기존 값 포함)가 가려지고, 다른 줄은 그대로 보인다.
func TestMaskSecrets(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	const old = "0LDpw"
	conf := "/etc/openldap/ldap.conf"
	for _, tc := range []struct{ path, text string }{
		{conf, "BINDPW " + old},
		{conf, "  bindpw\t" + old + " with " + old},
		{conf, "#bindpw " + old},
		{conf, "# 예전 값: bindpw=" + old},
		{"/etc/nslcd.conf", "rootpwmodpw " + old},
		{"/etc/nslcd.conf", "BindPW \"" + old + "\""},
		{"/etc/ntp.conf", "crypto randfile /x pw " + old},
		{"/etc/auto.appl", "/x -fstype=cifs,username=u,password=" + old + " ://s/x"},
		{"/etc/auto.appl", "/x -fstype=cifs,pass=" + old + ",ro \\\n" + old + " \\\n" + old},
		{"/etc/sssd/sssd.conf", "ldap_default_authtok = " + old},
		{"/etc/sssd/sssd.conf", "ldap_default_authtok=" + old + "=" + old},
		{"/etc/sssd/sssd.conf", ";LDAP_DEFAULT_AUTHTOK : " + old},
		{"/etc/sssd/sssd.conf", "ldap_default_authtok =\n  " + old + "\n\n# x\n\t" + old},
		{"/etc/sssd/sssd.conf", "idp_client_secret = " + old + "\r"},
		{"/etc/autofs_ldap_auth.conf", "    secret=\"" + old + "\""},
		{"/etc/autofs_ldap_auth.conf", "<c SECRET = '" + old + "\"" + old + "' encoded_secret=\"" + old + "\"/>"},
		{"/etc/autofs_ldap_auth.conf", "secret\n=\n  \"" + old + "\n" + old + "\" encoded_secret='\n" + old + "\n'"},
		{"/etc/autofs_ldap_auth.conf", "<!-- secret=\"" + old + "\" -->"},
	} {
		got := maskFile(t, tc.path, "", "before\n"+tc.text+"\nafter = 1\n")
		if strings.Contains(got, old) {
			t.Errorf("%s: 비밀번호가 보입니다: %q → %q", tc.path, tc.text, got)
		}
		if !strings.HasPrefix(got, "before\n") || !strings.HasSuffix(got, "\nafter = 1\n") || !strings.Contains(got, "****") {
			t.Errorf("%s: 다른 줄이 바뀌었거나 표시가 없습니다: %q → %q", tc.path, tc.text, got)
		}
	}

	// 비밀번호가 아닌 줄은 가리지 않는다.
	plain := "services = nss, pam\nmap passwd uid sAMAccountName\nbase passwd ou=p\nchpass_provider = ldap\nkeyfile /etc/chrony.keys\n"
	if got := maskFile(t, "/etc/nslcd.conf", "", plain); got != plain {
		t.Errorf("가리지 않아야 할 줄이 바뀌었습니다: %q", got)
	}

	// 이번에 적용할 비밀번호는 키가 없는 줄에 있어도 원문과 XML 형식 모두 가린다.
	pw := "a&b<c>\"e'\\f$g*[x"
	got := maskFile(t, "/etc/resolv.conf", pw, "x "+pw+" y\nz a&amp;b&lt;c&gt;&quot;e'\\f$g*[x w\n")
	if got != "x **** y\nz **** w\n" {
		t.Errorf("새 비밀번호가 가려지지 않았습니다: %q", got)
	}
}

// Go 의 비밀번호 키 판정(config.SecretKeyEnd, 양식의 {bindpw} 자리 검사에 씀)이 실제로 가리는 awk(mask_secrets)와
// 같은 줄에서 같은 자리를 가리키는지 비교한다. 한쪽 규칙만 고치면 이 시험이 깨진다.
func TestSecretKeyEndMatchesAwk(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash 가 없어 건너뜁니다")
	}
	lines := []string{
		"bindpw x", "  BINDPW\tx", "#bindpw x", "; ldap_default_authtok = x", "ldap_default_authtok=x=y",
		"rootpwmodpw x", "a b password=1 secret=2", "passwd = x", "passwd: x", "passwd x", "map passwd uid sAMAccountName",
		"base passwd ou=p", "chpass_provider = ldap", "mypass2 x", "keyfile /etc/chrony.keys", "", "services = nss, pam",
		"x\ty_secret_token9", "\xed\x95\x9c pw", "auth_header_value: v", "pwx bindpw", "crypto randfile /x pw k",
		"/x -fstype=cifs,password=p ://s/x", "/x -fstype=cifs,pass=p,ro", "idp_client_secret = x", "Secret=\"a b\"",
		`<c user="u" SECRET='x' encoded_secret="y"/>`, "a_pw_b x", "x_PW1 y", "pw_ x", "9pw", "{bindpw}", "bindpwZq9Zq9",
		"bindpw {dns1} x", "token", "tokens x", "Token0 1 2", "wp_pwd7=1", "pwd", "ä secret", "passphrase=1",
	}
	for _, path := range []string{"/etc/nslcd.conf", "/etc/autofs_ldap_auth.conf"} {
		for _, l := range lines {
			want := l + "\n"
			if p := config.SecretKeyEnd(l); p > 0 {
				want = l[:p] + " ****\n"
			}
			if got := maskFile(t, path, "", l+"\n"); got != want {
				t.Errorf("%s %q: awk %q, Go 기대 %q (SecretKeyEnd=%d)", path, l, got, want, config.SecretKeyEnd(l))
			}
		}
	}
}
