package kspart

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSetAccount(t *testing.T) {
	t.Cleanup(func() { SetAccount("") })
	if err := SetAccount("acct"); err != nil {
		t.Fatal(err)
	}
	if !SafeKSPath("/acct/acct/ks/a.cfg") || SafeKSPath("/user/acct/a.cfg") || SafeKSPath("/acct/a.cfg") || SafeKSPath("/acct/acct/../a.cfg") {
		t.Fatal("경로 검사")
	}
	for in, want := range map[string]string{
		"/acct/acct/ks/a.cfg":                    "/user/acct/ks/a.cfg",
		"/acct/acct/a.cfg.bak-20261228000000":    "/user/acct/a.cfg.bak-20261228000000",
		"/var/lib/tftpboot/pxelinux.cfg/C0000201": "/var/lib/tftpboot/pxelinux.cfg/C0000201",
	} {
		if got := RealPath(in); got != want {
			t.Errorf("RealPath(%s) = %s", in, got)
		}
	}
	p, err := ScanPXE([]byte("append inst.ks=nfs:srv:/acct/acct/ks/a.cfg quiet\n"))
	if err != nil || p.Path != "/acct/acct/ks/a.cfg" {
		t.Fatal(p, err)
	}
	for _, v := range []string{"/", "..", ".", "a b", "a;b", "a/b", "/a"} {
		if SetAccount(v) == nil {
			t.Fatal("틀린 값을 받아들임:", v)
		}
	}
	if err := SetAccount(""); err != nil || !SafeKSPath("/user/a.cfg") || RealPath("/user/a.cfg") != "/user/a.cfg" {
		t.Fatal("기본값", err)
	}
}

// 계정 경로 + Legacy 선택: pxelinux 만 바꾸고, 사본은 /user/계정 에 만들고, grub.cfg 는 건드리지 않는다.
func TestAccountLegacyApply(t *testing.T) {
	l := newLab(t)
	if err := SetAccount("acct"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetAccount("") })
	real := l.root + "/user/acct/ks"
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	l.ksA = "/acct/acct/ks/a.cfg"
	l.put(real+"/a.cfg", ksOrig, 0o640)
	l.put(l.legacy(11), appendFor(l.ksA), 0o644)
	grub := grubFor("/acct/acct/ks/none.cfg") // 읽었다면 호스트가 제외된다
	l.put(l.uefi(11), grub, 0o644)
	if err := os.Remove(l.legacy(13)); err != nil {
		t.Fatal(err)
	}
	l.c.Boot = "Legacy"
	s := l.scan(Host{ip(11), "A"}, Host{ip(13), "A"})
	if h := s.Hosts[0]; !h.OK() || len(h.Files) != 1 || h.Files[0].Kind != "Legacy" || h.Files[0].Original != l.ksA {
		t.Fatalf("스캔 = %+v", h)
	}
	if r := s.Hosts[1].Reason; r != "Legacy PXE 파일이 없습니다" {
		t.Fatalf("UEFI 만 있는 호스트: %q", r)
	}
	p := l.preview(s, 40960, ip(11))
	r, err := l.c.Apply(context.Background(), p, false)
	if err != nil {
		t.Fatal(err)
	}
	copy := "/acct/acct/ks/a_" + ip(11) + ".cfg"
	if got := l.get(real + "/a_" + ip(11) + ".cfg"); !strings.HasPrefix(got, "# kspart: source="+l.ksA+"\n") {
		t.Fatalf("사본 = %q", got)
	}
	if got := l.get(l.legacy(11)); !strings.Contains(got, ":"+copy) {
		t.Fatalf("pxelinux = %q", got)
	}
	if l.get(real+"/a.cfg") != ksOrig || l.get(l.uefi(11)) != grub {
		t.Fatal("원본이나 grub.cfg 가 바뀌었다")
	}
	for f := range l.snap() {
		if strings.HasPrefix(f, l.uefi(11)+".") {
			t.Fatal("grub.cfg 백업이 생겼다:", f)
		}
	}
	// 다시 스캔하면 사본에서 원본을 찾고, 덮어쓰기 백업도 실제 경로에 생긴다
	s = l.scan(Host{ip(11), "A"})
	p = l.preview(s, 51200, ip(11))
	r, err = l.c.Apply(context.Background(), p, true)
	if err != nil {
		t.Fatal(err)
	}
	cmds := strings.Join(r.RestoreCommands(), "\n")
	if !strings.Contains(cmds, "'/user/acct/ks/a_") || strings.Contains(cmds, "'/acct/acct/") {
		t.Fatalf("되돌리기 = %s", cmds)
	}
}
