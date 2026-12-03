package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const saveConf = `# 첫 줄 주석
site.MR.uri_order    =
site.HPC.uri_order=
s4.enabled = false

infra.base.uri1 = ldap://10.9.0.1/
infra.base.binddn = uid=svc,ou=user,ou=system,dc=example,dc=com
infra.base.bindpw = TEST_base
infra.base.dns = 10.9.1.1
infra.base.ntp = 10.9.2.1
infra.base.site.MR.uri_order = uri1
infra.base.site.MR.storage = stor1
infra.base.site.MR.mountpoint = /appl1

@template /etc/ntp.conf
site.MR.uri_order =
infra.new1.bindpw = 양식 안의 글자
server {ntp1}
@end
@template /etc/resolv.conf infra=base
# 주석 {그대로}

nameserver {dns1}
@end
`

// saveDraft 는 base 를 기준으로 만든 새 인프라입니다. c 는 화면을 시작할 때 읽은 설정입니다.
func saveDraft(c *Config, name string) Draft {
	return Draft{
		Infra: Infra{
			Name: name, DNS: []string{"10.0.1.1", "10.0.1.2"}, NTP: []string{"ntp1.example.com"},
			URI:    map[string]string{"uri1": "ldap://10.0.0.1/", "uri2": "ldap://10.0.0.2:389/", "uri3": "NONE"},
			BindDN: "uid=" + name + ",ou=user,ou=system,dc=example,dc=com", BindPW: "TEST_new",
			Sites: map[string]Site{
				"MR":  {Name: "MR", URIOrder: []string{"uri2", "uri1", "uri3"}, Storage: "stor-mr", Mountpoint: "/appl_mr", WapplMount: "/wappl_mr"},
				"HPC": {Name: "HPC", URIOrder: []string{"uri1", "uri2"}, Storage: "stor-hpc", Mountpoint: "/appl_hpc"},
				"X9":  {Name: "X9", URIOrder: []string{"uri1", "uri2"}, Storage: "stor-x9", Mountpoint: "/appl_x9"},
			},
			DefaultSite: "HPC",
			VIPs: []VIP{
				{Name: "v2", Net: netip.MustParsePrefix("10.1.20.0/24"), DNS: []string{"10.2.1.1"}, NTP: []string{"10.2.2.1", "10.2.2.2"}},
				{Name: "v1", Net: netip.MustParsePrefix("10.1.10.0/24"), DNS: []string{"10.1.1.1"}, NTP: []string{"10.1.2.1"}},
			},
			Templates: c.TemplatesFor("base", name),
		},
		SiteList: []string{"MR", "HPC", "X9"},
		Own:      map[string]bool{"MR": true},
		Common: map[string][]string{
			"MR": {"uri1", "uri2", "uri3"}, "HPC": {"uri1", "uri2"}, "X9": {"uri1", "uri2"},
		},
		Base: "base",
	}
}

func newConf(t *testing.T, data string) (string, *Config) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "conf")
	if err := os.WriteFile(p, []byte(data), 0o640); err != nil {
		t.Fatal(err)
	}
	c, err := ReadForInput(p)
	if err != nil {
		t.Fatal(err)
	}
	return p, c
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// shellGet 은 실제 ldap_check.sh 의 conf_get 으로 키를 읽습니다(키마다 한 줄).
func shellGet(t *testing.T, conf string, keys []string) map[string]string {
	t.Helper()
	const script = `LDAP_CHECK_EXPECT=0; CONFIG_FILE="$1"; check="$2"; shift 2
eval "$(sed -n '/^CONF_TEXT=""/,/^# conf_list/p' "$check")"
for k in "$@"; do printf '%s\n' "$(conf_get "$k")"; done`
	out, err := exec.Command("bash", append([]string{"-c", script, "bash", conf, "../../../ldap_check/ldap_check.sh"}, keys...)...).CombinedOutput()
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if err != nil || len(lines) != len(keys) {
		t.Fatalf("conf_get: %v, %d줄 (키 %d개)\n%s", err, len(lines), len(keys), out)
	}
	got := map[string]string{}
	for i, k := range keys {
		got[k] = lines[i]
	}
	return got
}

func checkShell(t *testing.T, conf string, d Draft, old *Config) {
	t.Helper()
	want := d.added(old)
	var keys []string
	for k := range want {
		keys = append(keys, k)
	}
	if got := shellGet(t, conf, keys); !reflect.DeepEqual(got, want) {
		for k := range want {
			if got[k] != want[k] {
				t.Errorf("셸에서 읽은 %s = %q, 기대 %q", k, got[k], want[k])
			}
		}
	}
}

func noTemp(t *testing.T, dir string) {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, ".*.tmp.*"))
	if len(m) > 0 {
		t.Errorf("임시 파일이 남음: %v", m)
	}
}

// U-08: 파일 모양마다 원래 바이트를 그대로 두고, 빈 공통 순서는 그 자리에서 채웁니다.
func TestSaveKeepsBytes(t *testing.T) {
	for _, c := range []struct{ name, data, eol string }{
		{"LF", saveConf, "\n"},
		{"끝 줄바꿈 없음", strings.TrimSuffix(saveConf, "\n"), "\n"},
		{"CRLF", strings.ReplaceAll(saveConf, "\n", "\r\n"), "\r\n"},
		{"CRLF 이고 끝 줄바꿈 없음", strings.TrimSuffix(strings.ReplaceAll(saveConf, "\n", "\r\n"), "\r\n"), "\r\n"},
		{"양식 줄 끝의 CR", strings.Replace(saveConf, "nameserver {dns1}\n", "nameserver {dns1}\r\r\n", 1), "\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, old := newConf(t, c.data)
			d := saveDraft(old, "new1")
			bak, warn, err := d.Save(p)
			if err != nil || warn != "" {
				t.Fatal(err, warn)
			}
			want := strings.Replace(c.data, "site.MR.uri_order    =", "site.MR.uri_order    = uri1,uri2,uri3", 1)
			want = strings.Replace(want, "site.HPC.uri_order=", "site.HPC.uri_order=uri1,uri2", 1)
			if !strings.HasSuffix(want, "\n") {
				want += c.eol
			}
			got := readFile(t, p)
			if !strings.HasPrefix(got, want+c.eol+"# 수동 입력으로 추가한 인프라: new1"+c.eol) {
				t.Errorf("원래 내용이 달라졌습니다:\n%q", got)
			}
			if n := strings.Count(got, "\nsite.X9.uri_order"); n != 1 {
				t.Errorf("없던 공통 순서는 한 줄만 추가해야 합니다: %d", n)
			}
			if c.eol == "\r\n" && strings.Count(got, "\n") != strings.Count(got, "\r\n") {
				t.Error("줄바꿈 방식이 섞였습니다")
			}
			if readFile(t, bak) != c.data {
				t.Error("백업이 원본과 다릅니다")
			}
			for _, f := range []string{p, bak, filepath.Join(filepath.Dir(p), ".conf.lock")} {
				if st, err := os.Stat(f); err != nil || st.Mode().Perm() != 0o600 {
					t.Errorf("%s: 권한이 600 이 아닙니다 (%v)", f, err)
				}
			}
			nc, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := d.compare(nc); err != nil {
				t.Error(err)
			}
			if tm := nc.Infras["new1"].Templates["/etc/resolv.conf"]; tm.Infra != "new1" || tm.Body != old.Infras["base"].Templates["/etc/resolv.conf"].Body {
				t.Errorf("전용 양식을 그대로 복사해야 합니다: %+v", tm)
			}
			checkShell(t, p, d, old)
			noTemp(t, filepath.Dir(p))

			// 두 번째 저장은 채운 공통 순서를 그대로 쓰고, 백업 이름이 겹치지 않아야 합니다.
			d2 := saveDraft(old, "new2")
			bak2, _, err := d2.Save(p)
			if err != nil || bak2 == bak || readFile(t, bak) != c.data || readFile(t, bak2) != got {
				t.Errorf("두 번째 저장: %v %s", err, bak2)
			}
			if n := strings.Count(readFile(t, p), "site.HPC.uri_order"); n != strings.Count(got, "site.HPC.uri_order") {
				t.Errorf("공통 순서가 중복됐습니다: %d", n)
			}
		})
	}
}

// 비밀번호가 설정 파일과 셸을 거쳐도 그대로여야 합니다.
func TestPasswordsSurvive(t *testing.T) {
	for _, pw := range []string{
		"=", "=a=b=", "#x", "a # b", "'q'", "\"q\"", "$HOME", "$(id)", "{dns1}", "\\", "\\n\\t", "a  b", "@template", "@end",
		"*[x]?", "!h", "&<>", ";|", "한글비밀번호", "-n", "%s", "infra.base.bindpw = x", "NONE", ",a,",
	} {
		if msg := CheckBindPW(pw); msg != "" {
			t.Errorf("%q: %s", pw, msg)
			continue
		}
		p, old := newConf(t, saveConf)
		d := saveDraft(old, "new1")
		d.Infra.BindPW = pw
		if _, _, err := d.Save(p); err != nil {
			t.Errorf("%q: %v", pw, err)
			continue
		}
		checkShell(t, p, d, old)
	}
	for _, pw := range []string{" a", "a ", "a\tb", "a\nb", "a\r", "\x00", "\x7f", "\xff", "a\xc2\xa0", "\xe3\x80\x80a", "a\xe2\x80\x8bb"} {
		if CheckBindPW(pw) == "" {
			t.Errorf("%q 를 막아야 합니다", pw)
		}
		// 검사를 거치지 않았더라도, 다시 읽은 값이 달라지는 비밀번호는 저장되지 않아야 합니다.
		p, old := newConf(t, saveConf)
		d := saveDraft(old, "new1")
		d.Infra.BindPW = pw
		if _, _, err := d.Save(p); err == nil {
			if c, err := Load(p); err != nil || c.Infras["new1"].BindPW != pw {
				t.Errorf("%q: 다른 값으로 저장됨", pw)
			}
		} else if readFile(t, p) != saveConf {
			t.Errorf("%q: 실패했는데 원본이 바뀜", pw)
		}
	}
}

func TestDuplicateOrderKeys(t *testing.T) {
	// 모두 빈 줄이면 어느 쪽을 읽어도 같도록 모두 채웁니다.
	data := strings.Replace(saveConf, "site.HPC.uri_order=\n", "site.HPC.uri_order=\nsite.MR.uri_order =  \n", 1)
	p, old := newConf(t, data)
	d := saveDraft(old, "new1")
	if _, _, err := d.Save(p); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); !strings.Contains(got, "site.MR.uri_order    = uri1,uri2,uri3\n") || !strings.Contains(got, "site.MR.uri_order =  uri1,uri2,uri3\n") {
		t.Errorf("빈 줄을 모두 채워야 합니다:\n%s", got)
	}
	checkShell(t, p, d, old)

	// 값이 다르면 입력하기 전에 줄 번호와 함께 멈춥니다.
	for _, v := range []string{"uri1,uri2", ""} {
		bad := strings.Replace(saveConf, "site.HPC.uri_order=\n", "site.HPC.uri_order=\nsite.MR.uri_order = "+v+"\nsite.MR.uri_order = uri2,uri1\n", 1)
		p := filepath.Join(t.TempDir(), "conf")
		if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadForInput(p); err == nil || !strings.Contains(err.Error(), p+":") || !strings.Contains(err.Error(), "site.MR.uri_order") {
			t.Errorf("중복된 키를 줄 번호와 함께 알려야 합니다: %v", err)
		}
	}
}

func TestSaveRefuses(t *testing.T) {
	p, old := newConf(t, saveConf)
	unchanged := func(what string) {
		t.Helper()
		if readFile(t, p) != saveConf {
			t.Errorf("%s: 원본이 바뀜", what)
		}
		if m, _ := filepath.Glob(p + ".bak.*"); len(m) > 0 {
			t.Errorf("%s: 백업이 남음 %v", what, m)
		}
		noTemp(t, filepath.Dir(p))
	}
	var dup *DupNameError
	if _, _, err := saveDraft(old, "base").Save(p); !errors.As(err, &dup) {
		t.Errorf("중복된 이름: %v", err)
	}
	unchanged("중복된 이름")

	var same *SameLDAPError
	d := saveDraft(old, "new1")
	d.Infra.URI = map[string]string{"uri1": "ldap://10.9.0.1/", "uri2": "NONE", "uri3": "NONE"}
	d.Infra.BindDN, d.Infra.BindPW = old.Infras["base"].BindDN, old.Infras["base"].BindPW
	if got := old.SameLDAP(d.Infra); got != "base" {
		t.Errorf("SameLDAP = %q", got)
	}
	if _, _, err := d.Save(p); !errors.As(err, &same) {
		t.Errorf("같은 LDAP 값: %v", err)
	}
	unchanged("같은 LDAP 값")

	// 확인한 뒤 공통 순서나 양식이 바뀌면 다시 확인하게 합니다.
	var stale *StaleError
	d = saveDraft(old, "new1")
	for what, data := range map[string]string{
		"공통 순서": strings.Replace(saveConf, "site.HPC.uri_order=", "site.HPC.uri_order=uri2,uri1", 1),
		"양식":    strings.Replace(saveConf, "nameserver {dns1}", "nameserver {dns2}", 1),
	} {
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := d.Save(p); !errors.As(err, &stale) {
			t.Errorf("%s 변경: %v", what, err)
		}
		if readFile(t, p) != data {
			t.Errorf("%s 변경: 원본이 바뀜", what)
		}
	}
	// 같은 값으로 채워졌거나 다른 인프라가 생긴 것은 문제가 아닙니다.
	data := strings.Replace(saveConf, "site.HPC.uri_order=", "site.HPC.uri_order=uri1, uri2", 1)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Save(p); err != nil {
		t.Errorf("같은 공통 순서: %v", err)
	}
}

func TestSaveSymlink(t *testing.T) {
	p, old := newConf(t, saveConf)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		if err := os.Chown(p, 12345, 12346); err != nil {
			t.Fatal(err)
		}
	}
	bak, _, err := saveDraft(old, "new1").Save(link)
	if err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(link); err != nil || to != p {
		t.Errorf("링크가 유지되어야 합니다: %q %v", to, err)
	}
	if filepath.Dir(bak) != filepath.Dir(p) {
		t.Errorf("백업은 실제 파일 옆에 있어야 합니다: %s", bak)
	}
	if os.Geteuid() == 0 {
		for _, f := range []string{p, bak, filepath.Join(filepath.Dir(p), ".conf.lock")} {
			st, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			if s := st.Sys().(*syscall.Stat_t); s.Uid != 12345 || s.Gid != 12346 {
				t.Errorf("%s: 소유자 %d:%d", f, s.Uid, s.Gid)
			}
		}
	}
	// 링크와 실제 파일은 같은 잠금을 씁니다.
	a, err := lockConf(link)
	if err != nil {
		t.Fatal(err)
	}
	defer a.unlock()
	f, err := os.OpenFile(filepath.Join(filepath.Dir(p), ".conf.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != syscall.EWOULDBLOCK {
		t.Errorf("실제 파일 쪽에서도 잠겨 있어야 합니다: %v", err)
	}
}

func TestLockFileSymlinkRefused(t *testing.T) {
	p, old := newConf(t, saveConf)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(filepath.Dir(p), ".conf.lock")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := saveDraft(old, "new1").Save(p); err == nil {
		t.Error("링크인 잠금 파일은 거부해야 합니다")
	}
	if readFile(t, p) != saveConf || readFile(t, victim) != "x" {
		t.Error("파일이 바뀌었습니다")
	}
}

func TestRemoveStale(t *testing.T) {
	p, _ := newConf(t, saveConf)
	dir := filepath.Dir(p)
	keep := []string{".conf.tmp.x", ".other.tmp.0123456789abcdef", "conf.tmp.0123456789abcdef"}
	for _, n := range append(keep, ".conf.tmp.0123456789abcdef") {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckWritable(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".conf.tmp.0123456789abcdef")); !os.IsNotExist(err) {
		t.Error("남은 임시 파일을 지워야 합니다")
	}
	for _, n := range keep {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("다른 파일은 지우면 안 됩니다: %v", err)
		}
	}
	if readFile(t, p) != saveConf {
		t.Error("확인만 해야 합니다")
	}
}

func TestConcurrentSaves(t *testing.T) {
	p, old := newConf(t, saveConf)
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, errs[i] = saveDraft(old, fmt.Sprintf("n%d", i/2)).Save(p) // 이름마다 두 번
		}(i)
	}
	wg.Wait()
	saved, dups := 0, 0
	for _, err := range errs {
		var dup *DupNameError
		switch {
		case err == nil:
			saved++
		case errors.As(err, &dup):
			dups++
		default:
			t.Error(err)
		}
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if saved != 6 || dups != 6 || len(c.Infras) != 7 {
		t.Errorf("저장 %d, 중복 %d, 인프라 %d", saved, dups, len(c.Infras))
	}
	noTemp(t, filepath.Dir(p))
}

func TestWriteOnce(t *testing.T) {
	p, old := newConf(t, saveConf)
	out := filepath.Join(t.TempDir(), "once")
	d := saveDraft(old, "manual")
	if err := d.WriteOnce(p, out); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(out); st.Mode().Perm() != 0o600 {
		t.Errorf("권한 %v", st.Mode())
	}
	c, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.compare(c); err != nil {
		t.Error(err)
	}
	if err := d.WriteOnce(p, out); !os.IsExist(err) {
		t.Errorf("이미 있는 파일을 덮어쓰면 안 됩니다: %v", err)
	}
	link := out + ".link"
	if err := os.Symlink(out+".target", link); err != nil {
		t.Fatal(err)
	}
	if err := d.WriteOnce(p, link); err == nil {
		t.Error("링크를 따라가면 안 됩니다")
	}
	if _, err := os.Stat(out + ".target"); !os.IsNotExist(err) || readFile(t, p) != saveConf {
		t.Error("다른 파일이 바뀌었습니다")
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Errorf("설정 폴더에 파일을 만들면 안 됩니다: %v", ents)
	}
}

// 인프라가 하나도 없는 설정에도 첫 인프라를 추가할 수 있습니다. 엔진은 지금처럼 오류입니다.
func TestFirstInfra(t *testing.T) {
	p, old := newConf(t, "site.MR.uri_order =\n")
	if _, err := Load(p); err == nil {
		t.Error("인프라가 없는 설정은 엔진에서 오류여야 합니다")
	}
	d := saveDraft(old, "new1")
	d.Base, d.Infra.Templates = "", old.TemplatesFor("", "new1")
	if _, _, err := d.Save(p); err != nil {
		t.Fatal(err)
	}
	checkShell(t, p, d, old)
}

// CCC 인프라도 Save / WriteOnce 로 저장하고 다시 읽었을 때 왕복이 같아야 합니다.
func TestSaveCCC(t *testing.T) {
	p, old := newConf(t, saveConf)
	d := Draft{
		Infra: Infra{
			Name:        "ccc1",
			Kind:        KindCCC,
			DNS:         []string{"10.10.3.10", "10.10.3.11"},
			NTP:         []string{"10.20.3.10"},
			URI:         map[string]string{"uri1": "ldap://10.10.3.20/", "uri2": "ldap://10.10.3.21/", "uri3": "NONE"},
			BindDN:      "uid=ccc{N}_search,ou=user,ou=system,dc=example,dc=com",
			BindPW:      "21_Ccc{N}",
			DefaultSite: "MR",
			VIPs: []VIP{
				{Name: "vip1", Net: netip.MustParsePrefix("10.3.10.0/24"), DNS: []string{"10.3.1.1"}, NTP: []string{"10.3.2.1"}},
			},
			Templates: old.TemplatesFor("", "ccc1"),
		},
		Common: map[string][]string{
			"MR":  {"uri1", "uri2", "uri3"},
			"HPC": {"uri2", "uri1", "uri3"},
		},
	}
	if _, warn, err := d.Save(p); err != nil || warn != "" {
		t.Fatalf("CCC Save 실패: %v %s", err, warn)
	}
	checkShell(t, p, d, old)

	nc, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.compare(nc); err != nil {
		t.Fatal(err)
	}
	orig := nc.Infras["ccc1"]
	if !orig.IsCCC() || orig.BindDN != d.Infra.BindDN || orig.BindPW != d.Infra.BindPW {
		t.Fatalf("다시 읽은 CCC 값이 다릅니다: %+v", orig)
	}

	// 읽은 CCC 인프라를 다시 저장해도 왕복이 같아야 합니다.
	d2 := Draft{Infra: orig}
	d2.Infra.Name = "ccc2"
	d2.Infra.BindPW = "21_Ccc{N}_v2"
	if _, warn, err := d2.Save(p); err != nil || warn != "" {
		t.Fatalf("CCC 재저장 실패: %v %s", err, warn)
	}
	nc2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := d2.compare(nc2); err != nil {
		t.Fatal(err)
	}

	// 기존 CCC 인프라가 있는 상태에서 다른 인프라가 새 공통 순서를 추가해도 저장할 수 있어야 합니다.
	d3 := saveDraft(nc2, "new1")
	d3.Infra.Sites["HPC"] = Site{Name: "HPC", URIOrder: []string{"uri2", "uri1", "uri3"}, Storage: "stor-hpc", Mountpoint: "/appl_hpc"}
	d3.Common = map[string][]string{"X9": {"uri1", "uri2"}}
	if _, warn, err := d3.Save(p); err != nil || warn != "" {
		t.Fatalf("CCC 공존 상태에서 새 공통 순서 저장 실패: %v %s", err, warn)
	}

	// WriteOnce 도 CCC 인프라를 쓸 수 있어야 합니다.
	out := filepath.Join(t.TempDir(), "once_ccc")
	d4 := Draft{Infra: orig}
	d4.Infra.Name = "manual_ccc"
	d4.Infra.Sites = nil
	if err := d4.WriteOnce(p, out); err != nil {
		t.Fatalf("CCC WriteOnce 실패: %v", err)
	}
	onceCfg, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if !onceCfg.Infras["manual_ccc"].IsCCC() {
		t.Errorf("WriteOnce 의 kind 가 유지되지 않았습니다: %+v", onceCfg.Infras["manual_ccc"])
	}
}
