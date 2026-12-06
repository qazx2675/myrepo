package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var editNow = time.Date(2026, 12, 7, 9, 8, 7, 0, time.UTC)

func TestCheckTemplateBody(t *testing.T) {
	cases := []struct {
		path, body string
		line       int
		sub        string
	}{
		{"/etc/ntp.conf", "server {ntp1} iburst\n", 0, ""},
		{"/etc/ntp.conf", "# 주석 {모름}\nserver {ntp9}\n", 2, "모르는 변수"},
		{"/etc/nslcd.conf", "uri {uri1}\nbindpw {bindpw}\nbase {binddn} {bindpw}\n", 3, "{bindpw}"},
		{"/etc/ntp.conf", "server a\n@end\n", 2, "@end"},
		{"/etc/ntp.conf", "server a\n  @template /etc/ntp.conf\n", 2, "@template"},
		{"/etc/ntp.conf", " \n\n", 1, "비어"},
		{"/etc/sudo-ldap.conf", "uri x\n", 1, "쓸 수 없는"},
		{"/etc/openldap/ldap.conf", "BINDDN {binddn}\n", 1, "소문자"},
	}
	for _, c := range cases {
		probs := CheckTemplateBody(c.path, c.body)
		if c.line == 0 {
			if len(probs) != 0 {
				t.Errorf("%q: 오류 없어야 함 %v", c.body, probs)
			}
			continue
		}
		if len(probs) != 1 || probs[0].Line != c.line || !strings.Contains(probs[0].Msg, c.sub) {
			t.Errorf("%q: %v, %d번째 줄 %q 기대", c.body, probs, c.line, c.sub)
		}
	}
}

func TestCommonTemplateAndDedicated(t *testing.T) {
	text := tplBase() + "@template /etc/ntp.conf\nserver {ntp1}\n@end\n@template /etc/ntp.conf infra=n2\nserver x\n@end\n"
	c, _, err := loadText(t, text)
	if err != nil {
		t.Fatal(err)
	}
	if tpl, ok := c.CommonTemplate("/etc/ntp.conf"); !ok || tpl.Body != "server {ntp1}\n" {
		t.Errorf("공통 양식 %+v %v", tpl, ok)
	}
	if _, ok := c.CommonTemplate("/etc/chrony.conf"); ok {
		t.Error("없는 양식")
	}
	if got := c.DedicatedInfras("/etc/ntp.conf"); strings.Join(got, ",") != "n2" {
		t.Errorf("전용 양식 인프라 %v", got)
	}
	if got := c.DedicatedInfras("/etc/chrony.conf"); len(got) != 0 {
		t.Errorf("전용 양식 인프라 %v", got)
	}
}

// 공통 양식 블록의 본문만 바뀌고 나머지(주석, 다른 블록, 인프라 전용 양식, 설정)는 글자 그대로입니다.
func TestSaveCommonTemplateReplace(t *testing.T) {
	head := "# 맨 위 주석\n" + tplBase() + "\n# 양식들\n"
	tail := "@template /etc/ntp.conf infra=n2\nserver dedicated\n@end\n\n# 끝 주석 @end\nbinddn_suffix = ou=after\n"
	old := head + "@template /etc/ntp.conf\n# old\nserver {ntp1}\n@end\n" + tail
	c, p, err := loadText(t, old)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	bak, err := SaveCommonTemplate(p, "/etc/ntp.conf", "server {ntp1} iburst\nserver {ntp2} iburst\n", editNow)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := head + "@template /etc/ntp.conf\nserver {ntp1} iburst\nserver {ntp2} iburst\n@end\n" + tail
	if string(got) != want {
		t.Errorf("설정 파일이 다릅니다\n%s", got)
	}
	if bak != p+".bak.20261207-090807" {
		t.Errorf("백업 이름 %s", bak)
	}
	if b, _ := os.ReadFile(bak); string(b) != old {
		t.Errorf("백업이 원본과 다릅니다")
	}
	for _, f := range []string{p, bak} {
		if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
			t.Errorf("%s 권한 %v", f, st.Mode().Perm())
		}
	}
	var left []string
	ents, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".lock") { // 저장 잠금 파일은 지우지 않는 파일입니다
			left = append(left, e.Name())
		}
	}
	if len(left) != 2 {
		t.Errorf("임시 파일이 남았습니다: %v", left)
	}
	nc, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if tpl, _ := nc.CommonTemplate("/etc/ntp.conf"); tpl.Body != "server {ntp1} iburst\nserver {ntp2} iburst\n" {
		t.Errorf("다시 읽은 본문 %q", tpl.Body)
	}
	_ = c
	// 같은 초에 한 번 더 저장해도 앞의 백업이 남습니다.
	bak2, err := SaveCommonTemplate(p, "/etc/ntp.conf", "server {ntp1}\n", editNow)
	if err != nil || bak2 == bak {
		t.Fatalf("두 번째 백업 %s %v", bak2, err)
	}
	if b, _ := os.ReadFile(bak); string(b) != old {
		t.Error("첫 백업이 덮어써졌습니다")
	}
}

func TestSaveCommonTemplateAppend(t *testing.T) {
	for _, tail := range []string{"", "\n", "\n\n"} {
		old := tplBase() + "# 끝" + tail
		_, p, err := loadText(t, old)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := SaveCommonTemplate(p, "/etc/chrony.conf", "server {ntp1} iburst", editNow); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(got), old) {
			t.Errorf("앞부분이 바뀌었습니다: %q", got)
		}
		if !strings.HasSuffix(string(got), "\n\n@template /etc/chrony.conf\nserver {ntp1} iburst\n@end\n") {
			t.Errorf("끝에 추가한 모양: %q", got)
		}
	}
}

func TestSaveCommonTemplateCRLF(t *testing.T) {
	old := strings.ReplaceAll(tplBase()+"@template /etc/ntp.conf\nold\n@end\n", "\n", "\r\n")
	_, p, err := loadText(t, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveCommonTemplate(p, "/etc/ntp.conf", "a {ntp1}\nb\n", editNow); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if want := strings.ReplaceAll(tplBase()+"@template /etc/ntp.conf\na {ntp1}\nb\n@end\n", "\n", "\r\n"); string(got) != want {
		t.Errorf("줄 끝이 섞였습니다: %q", got)
	}
}

func TestSaveCommonTemplateRejects(t *testing.T) {
	old := tplBase() + "@template /etc/ntp.conf\nold\n@end\n"
	_, p, err := loadText(t, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveCommonTemplate(p, "/etc/ntp.conf", "server {nope}\n", editNow); err == nil || !strings.Contains(err.Error(), "1번째 줄") {
		t.Errorf("모르는 변수는 저장하면 안 됩니다: %v", err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != old {
		t.Error("실패했는데 파일이 바뀌었습니다")
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Errorf("실패했는데 백업·임시 파일이 생겼습니다: %v", ents)
	}
}
