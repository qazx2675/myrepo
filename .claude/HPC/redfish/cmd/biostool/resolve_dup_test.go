package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 같은 서버를 "srv1" 과 "srv1-m" 으로 두 번 적으면 결과의 호스트 이름이 같아(srv1), check.res 에 같은 줄이 두 번 나오고
// difference 건수가 두 배로 세어지던 문제의 회귀 시험: 첫 줄만 남긴다 (두 목록에 있으면 -user-xml 쪽).
// 같은 서버를 IP 와 이름으로 적어도 한 대이고, 태그는 먼저 적은 줄의 것을 쓴다. XML 대상은 주소가 같아도 이름마다 한 대.
func TestClassifyTargetsSameIP(t *testing.T) {
	hosts := filepath.Join(t.TempDir(), "hosts")
	must(t, os.WriteFile(hosts, []byte("10.0.0.1 srv1-m\n10.0.0.9 c1-m c2-m\n"), 0o600))
	var warn bytes.Buffer
	old := prepareWarnOut
	prepareWarnOut = &warn
	defer func() { prepareWarnOut = old }()
	got, err := classifyTargets(&Config{XMLHostPrefix: []string{"c"}}, []string{"10.0.0.1 svr", "srv1 ser", "10.0.0.1:443 x", "10.0.0.1:8443", "c1", "c2", "10.0.0.7", "[10.0.0.7]:443 late"}, nil, hosts)
	must(t, err)
	var names []string
	for _, x := range got {
		names = append(names, x.Hostname+"/"+x.Tag)
	}
	if s := strings.Join(names, " "); s != "10.0.0.1/svr 10.0.0.1:8443/ c1/ c2/ 10.0.0.7/late" {
		t.Errorf("%s", s)
	}
	for _, w := range []string{"3줄을 뺐습니다", "srv1(=10.0.0.1)", "10.0.0.1 는 svr (뒤에 적은 ser 는 쓰지 않음)"} {
		if !strings.Contains(warn.String(), w) {
			t.Errorf("알림에 %q 없음: %s", w, warn.String())
		}
	}
}

func TestClassifyTargetsDropsSameHostname(t *testing.T) {
	hosts := filepath.Join(t.TempDir(), "hosts")
	must(t, os.WriteFile(hosts, []byte("10.0.0.1 srv1-m\n10.0.0.2 srv2-m\n"), 0o600))
	got, err := classifyTargets(&Config{}, []string{"srv1 a", "srv1-m b", "srv1:8443", "srv2", "10.0.0.1"}, []string{"srv2-m"}, hosts)
	must(t, err)
	var names []string
	for _, x := range got {
		names = append(names, x.Hostname+"/"+x.Tag+map[bool]string{true: "/xml"}[x.XML])
	}
	want := []string{"srv1/a", "srv1:8443/", "srv2//xml"}
	if len(names) != len(want) {
		t.Fatalf("대상 %q (기대 %q)", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("대상 %q (기대 %q)", names, want)
		}
	}
}
