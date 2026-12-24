package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 같은 서버를 "srv1" 과 "srv1-m" 으로 두 번 적으면 결과의 호스트 이름이 같아(srv1), check.res 에 같은 줄이 두 번 나오고
// difference 건수가 두 배로 세어지던 문제의 회귀 시험: 첫 줄만 남긴다 (두 목록에 있으면 -user-xml 쪽).
func TestClassifyTargetsDropsSameHostname(t *testing.T) {
	hosts := filepath.Join(t.TempDir(), "hosts")
	must(t, os.WriteFile(hosts, []byte("10.0.0.1 srv1-m\n10.0.0.2 srv2-m\n"), 0o600))
	got, err := classifyTargets(&Config{}, []string{"srv1 a", "srv1-m b", "srv1:8443", "srv2", "10.0.0.1"}, []string{"srv2-m"}, hosts)
	must(t, err)
	var names []string
	for _, x := range got {
		names = append(names, x.Hostname+"/"+x.Tag+map[bool]string{true: "/xml"}[x.XML])
	}
	want := []string{"srv1/a", "srv1:8443/", "10.0.0.1/", "srv2//xml"}
	if len(names) != len(want) {
		t.Fatalf("대상 %q (기대 %q)", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("대상 %q (기대 %q)", names, want)
		}
	}
}
