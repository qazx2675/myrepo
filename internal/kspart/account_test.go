package kspart

import "testing"

func TestSetAccount(t *testing.T) {
	t.Cleanup(func() { SetAccount("") })
	for _, v := range []string{"acct", "/acct", "/acct/"} {
		if err := SetAccount(v); err != nil {
			t.Fatal(v, err)
		}
		if !SafeKSPath("/acct/ks/a.cfg") || SafeKSPath("/user/a.cfg") || SafeKSPath("/acct2/a.cfg") || SafeKSPath("/acct/../a.cfg") {
			t.Fatal("경로 검사:", v)
		}
	}
	p, err := ScanPXE([]byte("linuxefi /acct/vmlinuz inst.ks=nfs:srv:/acct/ks/a.cfg quiet\n"))
	if err != nil || p.Path != "/acct/ks/a.cfg" {
		t.Fatal(p, err)
	}
	// 정한 계정이 다른 경로의 일부로만 나오면 거절한다
	if _, err := ScanPXE([]byte("linuxefi /vmlinuz inst.ks=nfs:srv:/data/acct/a.cfg\n")); err == nil {
		t.Fatal("경로 일부를 받아들임")
	}
	for _, v := range []string{"/", "..", "a b", "a;b", "a/../b"} {
		if SetAccount(v) == nil {
			t.Fatal("틀린 값을 받아들임:", v)
		}
	}
	if err := SetAccount(""); err != nil || !SafeKSPath("/user/a.cfg") || SafeKSPath("/acct/a.cfg") {
		t.Fatal("기본값", err)
	}
}
