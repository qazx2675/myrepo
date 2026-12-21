package autostart

import "testing"

func TestMatch(t *testing.T) {
	pats := []string{"svr*", "db0[1-3]", "pub-node"}
	cases := map[string]bool{
		"svr1": true, "svr2.example.com": true, "SVR10": true, "web1": false,
		"db02": true, "db04": false, "mysvr1": false, "": false, "pub-node.corp": true,
	}
	for h, want := range cases {
		if _, got := Match(h, pats); got != want {
			t.Errorf("%q: got %v want %v", h, got, want)
		}
	}
}

func TestSSHTarget(t *testing.T) {
	cases := map[string]string{
		"ssh pub1":              "pub1",
		"ssh user@pub1":         "pub1",
		"ssh -p 2222 pub1":      "pub1",
		"ssh -l root pub1.corp": "pub1.corp",
		"ssh -X -i key pub1":    "pub1",
		"ssh -p2222 pub1":       "pub1",
		"ssh ssh://u@pub1:22":   "pub1",
		"ssh pub1 ls":           "",
		"ssh -T pub1":           "",
		"ssh -N -L 1:a:2 pub1":  "",
		"ssh pub1 'uptime'":     "",
		"ssh pub1 > out":        "",
		"sshx pub1":             "",
		"ssh":                   "",
		"ssh -o Port=22 pub1":   "pub1",
		"ssh -fN pub1":          "",
	}
	for l, want := range cases {
		h, ok := SSHTarget(l)
		if (want == "") == ok || h != want && ok {
			t.Errorf("%q: got %q %v want %q", l, h, ok, want)
		}
	}
}
