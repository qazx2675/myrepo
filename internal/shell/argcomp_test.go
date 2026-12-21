package shell

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func names(cs []cand) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.text)
	}
	return out
}

func has(cs []cand, want ...string) bool {
	m := map[string]bool{}
	for _, c := range cs {
		m[c.text] = true
	}
	for _, w := range want {
		if !m[w] {
			return false
		}
	}
	return true
}

func testSession(t *testing.T) *Session {
	d := t.TempDir()
	for _, u := range []string{"sshd.service", "sshd.socket", "chronyd.service", "multi-user.target", "getty@.service", "nfs-server.service"} {
		os.WriteFile(filepath.Join(d, u), []byte("[Unit]\n"), 0644)
	}
	os.Mkdir(filepath.Join(d, "multi-user.target.wants"), 0755)
	old := unitDirs
	unitDirs = []string{d}
	t.Cleanup(func() { unitDirs = old })
	return &Session{cmds: newCmdCache()}
}

func TestArgCandsSystemctl(t *testing.T) {
	s := testSession(t)
	cs, ok := s.argCands([]string{"systemctl"}, "st")
	if !ok || !reflect.DeepEqual(names(cs), []string{"status", "start", "stop"}) {
		t.Fatalf("subcommands %v %v", ok, names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl", "status"}, "ss")
	if !reflect.DeepEqual(names(cs), []string{"sshd", "sshd.socket"}) {
		t.Fatalf("units %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl", "restart"}, "sshd.")
	if !has(cs, "sshd.service", "sshd.socket") {
		t.Fatalf("units with dot %v", names(cs))
	}
	cs, _ = s.argCands([]string{"sudo", "systemctl", "--no-pager", "status"}, "chr")
	if !reflect.DeepEqual(names(cs), []string{"chronyd"}) {
		t.Fatalf("sudo + option skip %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl"}, "--no-p")
	if !reflect.DeepEqual(names(cs), []string{"--no-pager"}) {
		t.Fatalf("option %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl", "status"}, "--ty")
	if len(cs) != 1 || cs[0].text != "--type=" || !cs[0].noSpace {
		t.Fatalf("root option from sub %+v", cs)
	}
	cs, _ = s.argCands([]string{"systemctl"}, "--type=ti")
	if !reflect.DeepEqual(names(cs), []string{"--type=timer"}) {
		t.Fatalf("--opt=value %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl", "-t"}, "ser")
	if !reflect.DeepEqual(names(cs), []string{"service"}) {
		t.Fatalf("-t value %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl", "isolate"}, "m")
	if !reflect.DeepEqual(names(cs), []string{"multi-user.target"}) {
		t.Fatalf("targets %v", names(cs))
	}
	cs, _ = s.argCands([]string{"journalctl", "-u"}, "ss")
	if !has(cs, "sshd") {
		t.Fatalf("journalctl -u %v", names(cs))
	}
	cs, _ = s.argCands([]string{"journalctl"}, "--unit=nf")
	if !reflect.DeepEqual(names(cs), []string{"--unit=nfs-server"}) {
		t.Fatalf("--unit= %v", names(cs))
	}
	cs, _ = s.argCands([]string{"service"}, "ss")
	if !reflect.DeepEqual(names(cs), []string{"sshd"}) {
		t.Fatalf("service %v", names(cs))
	}
	cs, _ = s.argCands([]string{"service", "sshd"}, "re")
	if !has(cs, "restart", "reload") {
		t.Fatalf("service sshd %v", names(cs))
	}
}

func TestArgCandsNested(t *testing.T) {
	s := testSession(t)
	cs, _ := s.argCands([]string{"nmcli", "connection"}, "s")
	if !reflect.DeepEqual(names(cs), []string{"show"}) {
		t.Fatalf("nmcli con %v", names(cs))
	}
	cs, _ = s.argCands([]string{"nmcli", "con"}, "u")
	if !reflect.DeepEqual(names(cs), []string{"up"}) {
		t.Fatalf("nmcli alias %v", names(cs))
	}
	cs, _ = s.argCands([]string{"ip", "addr"}, "sh")
	if !reflect.DeepEqual(names(cs), []string{"show"}) {
		t.Fatalf("ip addr %v", names(cs))
	}
	cs, _ = s.argCands([]string{"dnf", "-y"}, "inst")
	if !reflect.DeepEqual(names(cs), []string{"install"}) {
		t.Fatalf("dnf after option %v", names(cs))
	}
	cs, _ = s.argCands([]string{"yum", "clean"}, "a")
	if !reflect.DeepEqual(names(cs), []string{"all"}) {
		t.Fatalf("yum clean %v", names(cs))
	}
	cs, _ = s.argCands([]string{"ipmitool", "chassis", "power"}, "c")
	if !reflect.DeepEqual(names(cs), []string{"cycle"}) {
		t.Fatalf("ipmitool %v", names(cs))
	}
}

func TestArgCandsFallback(t *testing.T) {
	s := testSession(t)
	// 표에 하위 명령이 없는 자리·파일 경로·변수는 파일 완성으로 (ok=false)
	for _, c := range []struct {
		words []string
		raw   string
	}{
		{[]string{"vi"}, "fo"},
		{[]string{"systemctl", "status"}, "/etc/"},
		{[]string{"cat"}, "./a"},
		{[]string{"tar", "-czf"}, "x"},
		{[]string{"ssh"}, "svr"},
		{[]string{"dnf", "install"}, "vim"},
	} {
		if cs, ok := s.argCands(c.words, c.raw); ok && len(cs) > 0 {
			t.Errorf("%v %q: want fallback, got %v", c.words, c.raw, names(cs))
		}
	}
}

func TestArgCandsUserConf(t *testing.T) {
	s := testSession(t)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "etc"), 0755)
	os.WriteFile(filepath.Join(home, "etc", "complete.conf"), []byte("# 사이트 도구\r\nmytool : deploy rollback --env=\r\nmytool --env : prod dev\r\nsystemctl : my-extra\r\n"), 0644)
	s.cfg.Home = home
	t.Cleanup(func() { argSpecCache.merged = nil })
	cs, _ := s.argCands([]string{"mytool"}, "")
	if !reflect.DeepEqual(names(cs), []string{"deploy", "rollback"}) {
		t.Fatalf("conf subs %v", names(cs))
	}
	cs, _ = s.argCands([]string{"mytool"}, "--env=p")
	if !reflect.DeepEqual(names(cs), []string{"--env=prod"}) {
		t.Fatalf("conf opt value %v", names(cs))
	}
	cs, _ = s.argCands([]string{"systemctl"}, "my")
	if !reflect.DeepEqual(names(cs), []string{"my-extra"}) {
		t.Fatalf("conf adds to builtin %v", names(cs))
	}
}

func TestParseManOptions(t *testing.T) {
	src := strings.Join([]string{
		`.TH FOO 1`,
		`.SH OPTIONS`,
		`.TP`,
		`.BR \-a ", " \-\-all`,
		`show all`,
		`.TP`,
		`\fB\-\-color\fR[=\fIWHEN\fR]`,
		`.IP "\fB\-n\fR, \fB\-\-lines\fR=\fINUM\fR"`,
		`text with -x inside a sentence is not an option line`,
		`.It Fl v`,
		`.Op Fl q Ar file`,
		`\-1 one per line`,
		`-123456 not an option`,
	}, "\n")
	got := parseManOptions(src)
	want := []string{"--all", "--color", "--lines=", "-1", "-a", "-n", "-q", "-v"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestManOptionsRealPage(t *testing.T) {
	for _, cmd := range []string{"ls", "tar", "grep", "psql"} {
		if findMan(cmd) == "" {
			continue
		}
		if o := manOptions(cmd); len(o) < 3 {
			t.Errorf("%s: too few options from man: %v", cmd, o)
		}
		return
	}
	t.Skip("man 페이지 없음")
}
