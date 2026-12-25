package sshjump

import (
	"reflect"
	"strings"
	"testing"
)

func TestValue(t *testing.T) {
	for in, want := range map[string]string{
		"jumphost": "jumphost", " admin@jumphost:2222 ": "admin@jumphost:2222", "a,b": "a,b",
		"": "", "off": "", "OFF": "", "0": "", "no": "", "a b": "", "-oProxyCommand=x": "", "a;b": "", "$x": "",
	} {
		if got := Value(in); got != want {
			t.Errorf("Value(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		prog  string
		args  string
		dests []string
		opts  []string
		skip  bool
	}{
		{"ssh", "node7", []string{"node7"}, nil, false},
		{"ssh", "-p 2222 -l admin node7 uptime -a", []string{"node7"}, []string{"-p", "2222", "-l", "admin"}, false},
		{"ssh", "-tt root@node7", []string{"root@node7"}, nil, false},
		{"ssh", "-o ConnectTimeout=3 node7", []string{"node7"}, []string{"-o", "ConnectTimeout=3"}, false},
		{"ssh", "-J jumphost node7", nil, nil, true},
		{"ssh", "-Jjumphost node7", nil, nil, true},
		{"ssh", "-o ProxyJump=b node7", nil, nil, true},
		{"ssh", "-oProxyCommand=nc node7", nil, nil, true},
		{"ssh", "-W h:22 b", nil, nil, true},
		{"ssh", "-v", nil, nil, true},
		{"scp", "a.txt node7:/tmp/", []string{"node7"}, nil, false},
		{"scp", "-P 2222 -r dir root@node7:/tmp", []string{"root@node7"}, []string{"-p", "2222"}, false},
		{"scp", "node7:/etc/hosts .", []string{"node7"}, nil, false},
		{"scp", "./a:b /tmp/x", nil, nil, true},
		{"scp", "a b", nil, nil, true},
		{"scp", "n1:/a n2:/b", nil, nil, true},
		{"scp", "-o ProxyJump=b a n1:/x", nil, nil, true},
		{"scp", "[fe80::1]:/x .", []string{"[fe80::1]"}, nil, false},
	}
	for _, c := range cases {
		p := Parse(c.prog, strings.Fields(c.args))
		if (p.Skip != "") != c.skip {
			t.Errorf("%s %s: skip=%q", c.prog, c.args, p.Skip)
			continue
		}
		if c.skip {
			continue
		}
		if !reflect.DeepEqual(p.Dests, c.dests) || !reflect.DeepEqual(p.Opts, c.opts) {
			t.Errorf("%s %s: dests %v opts %v", c.prog, c.args, p.Dests, p.Opts)
		}
	}
}

func TestHostOf(t *testing.T) {
	for in, want := range map[string]string{
		"node7": "node7", "root@node7": "node7", "ssh://u@node7:2222": "node7", "[fe80::1]": "fe80::1",
		"u@[fe80::1]": "fe80::1", "fe80::1": "fe80::1", "jumphost:2222": "jumphost", "10.0.0.5": "10.0.0.5",
	} {
		if got := hostOf(in); got != want {
			t.Errorf("hostOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDecide(t *testing.T) {
	oc, or, oh := sshConfig, reachable, hostname
	defer func() { sshConfig, reachable, hostname = oc, or, oh }()
	cfg := map[string]string{"web": "10.9.0.5", "prox": "x"}
	sshConfig = func(opts []string, d string) (string, bool) {
		h := hostOf(d)
		if d == "prox" {
			return "x", true
		}
		if v, ok := cfg[h]; ok {
			return v, false
		}
		return h, false
	}
	pinged := []string{}
	reachable = func(h string) bool {
		pinged = append(pinged, h)
		return !strings.HasPrefix(h, "10.9.") && !strings.HasPrefix(h, "far")
	}
	hostname = func() (string, error) { return "mysvr.example", nil }
	p := func(prog, a string) Plan { return Parse(prog, strings.Fields(a)) }
	for _, c := range []struct {
		jump, prog, args string
		use              bool
	}{
		{"jumphost", "ssh", "near1", false},
		{"jumphost", "ssh", "far1", true},
		{"jumphost", "ssh", "root@far1 uptime", true},
		{"jumphost", "ssh", "web", true}, // ~/.ssh/config 별칭의 HostName 으로 ping
		{"jumphost", "ssh", "prox", false},
		{"jumphost", "ssh", "jumphost", false},
		{"admin@jumphost:2222", "ssh", "jumphost.example", false},
		{"jumphost", "ssh", "-J other far1", false},
		{"jumphost", "scp", "a far2:/tmp", true},
		{"jumphost", "scp", "a near2:/tmp", false},
		{"", "ssh", "far1", false},
		{"mysvr", "ssh", "far1", false}, // 지금 서버가 경유 서버
	} {
		if use, why := Decide(c.jump, p(c.prog, c.args)); use != c.use {
			t.Errorf("%s %s %s: use=%v (%s)", c.jump, c.prog, c.args, use, why)
		}
	}
	if !strings.Contains(strings.Join(pinged, " "), "10.9.0.5") {
		t.Errorf("별칭의 실제 이름으로 ping 해야 함: %v", pinged)
	}
}

func TestArgsNotice(t *testing.T) {
	if got := Args("ssh", "jumphost", []string{"-p", "22", "far1"}); !reflect.DeepEqual(got, []string{"-J", "jumphost", "-p", "22", "far1"}) {
		t.Errorf("ssh args %v", got)
	}
	if got := Args("scp", "jumphost", []string{"a", "far1:/x"}); !reflect.DeepEqual(got, []string{"-o", "ProxyJump=jumphost", "a", "far1:/x"}) {
		t.Errorf("scp args %v", got)
	}
	n := Notice("jumphost", "far1")
	for _, w := range []string{"far1", "jumphost 경유", "끄기: F3", "예전처럼 jumphost 에 먼저"} {
		if !strings.Contains(n, w) {
			t.Errorf("안내에 %q 없음: %q", w, n)
		}
	}
	if strings.Count(n, "\n") != 2 {
		t.Errorf("안내는 두 줄: %q", n)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]int{"OpenSSH_7.4p1, OpenSSL 1.0.2k-fips": 704, "OpenSSH_8.0p1": 800, "OpenSSH_5.3p1": 503, "xx": 0, "OpenSSH_9.10p1": 910} {
		if got := parseVersion(in); got != want {
			t.Errorf("parseVersion(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestRoute(t *testing.T) {
	oc, or, oh, ov := sshConfig, reachable, hostname, sshVersion
	defer func() { sshConfig, reachable, hostname, sshVersion = oc, or, oh, ov }()
	sshConfig = func(_ []string, d string) (string, bool) { return hostOf(d), false }
	reachable = func(h string) bool { return h == "near1" }
	hostname = func() (string, error) { return "mysvr", nil }
	for _, c := range []struct {
		jump, host   string
		ver          int
		args, notice string
	}{
		{"", "far1", 800, "far1", ""},
		{"jumphost", "near1", 800, "near1", ""},
		{"jumphost", "far1", 800, "-J jumphost far1", "경유로 접속"},
		{"jumphost", "far1", 606, "far1", "직접 접속합니다"},
	} {
		sshVersion = func() int { return c.ver }
		got, notice := Route("ssh", c.jump, []string{c.host})
		if strings.Join(got, " ") != c.args || !strings.Contains(notice, c.notice) || (c.notice == "") != (notice == "") {
			t.Errorf("%+v: %q, %q", c, got, notice)
		}
	}
}
