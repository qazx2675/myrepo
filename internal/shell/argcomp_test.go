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

func descOf(cs []cand, text string) string {
	for _, c := range cs {
		if c.text == text {
			return c.desc
		}
	}
	return "?"
}

func TestArgCandsImprovements(t *testing.T) {
	s := testSession(t)
	// A: 설명
	cs, _ := s.argCands([]string{"systemctl"}, "st")
	if descOf(cs, "status") != "상태 보기" || descOf(cs, "stop") != "멈춤" {
		t.Fatalf("desc %+v", cs)
	}
	cs, _ = s.argCands([]string{"ls"}, "-")
	if descOf(cs, "-l") == "" || descOf(cs, "--all") != "숨김 파일까지" {
		t.Fatalf("option desc %+v", cs)
	}
	// B: 붙여 쓴 짧은 옵션
	cs, _ = s.argCands([]string{"ls"}, "-la")
	if !reflect.DeepEqual(names(cs), []string{"-la"}) || cs[0].noSpace {
		t.Fatalf("combined %+v", cs)
	}
	if cs, _ := s.argCands([]string{"ls"}, "-lq"); len(cs) != 0 {
		t.Fatalf("combined with unknown letter %+v", cs)
	}
	// C: 이미 친 옵션 빼기
	cs, _ = s.argCands([]string{"systemctl", "--no-pager", "--type=service"}, "--")
	for _, c := range cs {
		if c.text == "--no-pager" || c.text == "--type=" {
			t.Fatalf("typed option listed again: %v", names(cs))
		}
	}
	if !has(cs, "--all", "--full") {
		t.Fatalf("others missing %v", names(cs))
	}
	// 같은 옵션을 이미 쳤어도 그 하나만 남으면 그대로 (후보 1개면 설명 없음)
	cs, _ = s.argCands([]string{"systemctl", "--no-pager"}, "--no-l")
	if !reflect.DeepEqual(names(cs), []string{"--no-legend"}) || cs[0].desc != "" {
		t.Fatalf("single %+v", cs)
	}
}

func TestArgDescToggle(t *testing.T) {
	s := testSession(t)
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "etc"), 0755)
	conf := filepath.Join(home, "etc", "complete.conf")
	os.WriteFile(conf, []byte("desc off\n"), 0644)
	s.cfg.Home = home
	t.Cleanup(func() { argSpecCache.merged = nil })
	cs, _ := s.argCands([]string{"systemctl"}, "st")
	for _, c := range cs {
		if c.desc != "" {
			t.Fatalf("desc off but %+v", c)
		}
	}
	os.WriteFile(conf, []byte("desc on\ndesc systemctl status 내 설명\n"), 0644)
	cs, _ = s.argCands([]string{"systemctl"}, "st")
	if descOf(cs, "status") != "내 설명" || descOf(cs, "stop") != "멈춤" {
		t.Fatalf("desc on + override %+v", cs)
	}
}

func TestParseManDescs(t *testing.T) {
	src := strings.Join([]string{
		`.TP`,
		`\fB\-a\fR, \fB\-\-all\fR`,
		`do not ignore entries starting with . And more text.`,
		`.TP`,
		`\fB\-\-color\fR[=\fIWHEN\fR]`,
		`colorize the output`,
		`.SH SEE ALSO`,
		`text after`,
	}, "\n")
	opts, d := parseManPage(src)
	if len(opts) != 3 || d["-a"] != "do not ignore entries starting with" || d["--all"] != d["-a"] || d["--color"] != "colorize the output" {
		t.Fatalf("%v %q", opts, d)
	}
}

func TestListLayouts(t *testing.T) {
	s := &Session{cols: 60, rows: 30}
	short, long := splitShortLong([]cand{{show: "-a"}, {show: "--all"}, {show: "-l"}})
	if len(short) != 2 || len(long) != 1 {
		t.Fatalf("split %v %v", short, long)
	}
	if a, b := splitShortLong([]cand{{show: "-a"}, {show: "file"}}); a != nil || b != nil {
		t.Fatal("mixed list must not split")
	}
	if l := s.wrapLine([]cand{{show: "-a"}, {show: "-b"}}); !reflect.DeepEqual(l, []string{"-a -b"}) {
		t.Fatalf("wrap %v", l)
	}
	l := s.descLines([]cand{{show: "status", desc: "상태 보기"}, {show: "start", desc: strings.Repeat("길다 ", 30)}})
	if len(l) != 2 || !strings.Contains(l[0], "상태 보기") || !strings.Contains(l[1], "…") {
		t.Fatalf("desc lines %q", l)
	}
}

func TestArgCandsBundledFastfind(t *testing.T) {
	s := testSession(t)
	for _, c := range []struct {
		words []string
		raw   string
		want  []string
	}{
		{[]string{"fastfind"}, "da", []string{"daemon"}},
		{[]string{"fastfind", "daemon"}, "-ro", []string{"-roots"}},
		{[]string{"fastfind", "reindex"}, "-w", []string{"-wait"}},
		{[]string{"fastfind", "-color"}, "al", []string{"always"}},
		{[]string{"srv_handover"}, "--au", []string{"--auto"}},
		{[]string{"srv_handover", "cron"}, "in", []string{"install"}},
	} {
		cs, ok := s.argCands(c.words, c.raw)
		if !ok || !has(cs, c.want...) {
			t.Errorf("%v %q: %v %v, want %v", c.words, c.raw, ok, names(cs), c.want)
		}
		for _, w := range c.want {
			// 색상 값(always)은 설명 대상이 아니다
			if w != "always" && argSpecCache.descFor(c.words[0], w) == "" {
				t.Errorf("%v: %s 에 설명 없음", c.words, w)
			}
		}
	}
}

func TestArgKspart(t *testing.T) {
	var a argSpecs
	n := a.specs(t.TempDir())["kspart"]
	if n == nil || len(n.opts) != 2 {
		t.Fatalf("kspart 옵션 표가 없음: %+v", n)
	}
}
