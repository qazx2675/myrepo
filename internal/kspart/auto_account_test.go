package kspart

import (
	"context"
	"os"
	"strings"
	"testing"
)

// PXE 파일은 /계정/계정/....cfg, 실제 파일은 /user/계정/....cfg, part 줄은 nvme xfs (값은 예시).
const ksSite = `#version=RHEL8
text
ignoredisk --only-use=nvme0n1
clearpart --all --initlabel --drives=nvme0n1
part /boot/efi --fstype="efi" --ondisk=nvme0n1 --size=512 --fsoptions="umask=0077,shortname=winnt"
part swap --fstype=swap --ondisk=nvme0n1 --size=65536
part / --fstype=xfs --ondisk=nvme0n1 --size=30720
part /var --fstype=xfs --ondisk=nvme0n1 --size=20480
part /tmp  --fstype=xfs --ondisk=nvme0n1 --size=1 --grow

%packages
@core
%end
`

// 환경 변수 없이도 /계정/계정/....cfg 를 /user/계정/....cfg 로 읽고, part 줄을 바꾼 사본을 만든다.
func TestAccountPathWithoutEnv(t *testing.T) {
	for _, boot := range []string{"Legacy", "UEFI"} {
		t.Run(boot, func(t *testing.T) {
			l := newLab(t)
			real := l.root + "/user/acct/ks"
			if err := os.MkdirAll(real, 0o755); err != nil {
				t.Fatal(err)
			}
			src := "/acct/acct/ks/site.cfg"
			l.put(real+"/site.cfg", ksSite, 0o644)
			pxe := l.legacy(11)
			l.put(l.legacy(11), appendFor(src), 0o644)
			if boot == "UEFI" {
				pxe = l.uefi(11)
				l.put(pxe, grubFor(src), 0o644)
			}
			l.c.Boot = boot
			s := l.scan(Host{ip(11), ""})
			h := s.Hosts[0]
			if !h.OK() || h.Files[0].Original != src {
				t.Fatalf("스캔 = %+v", h)
			}
			lay := Layout{Parts: []Part{
				{Mount: "/boot/efi", SizeMiB: 512},
				{Mount: "/", SizeMiB: 102400},
				{Mount: "/var", SizeMiB: 51200},
				{Mount: "/tmp", Rest: true},
			}}
			p, err := l.c.Preview(context.Background(), s, []string{ip(11)}, map[string]GroupEdit{"": {Layout: lay}})
			if err != nil || len(p.Files) != 1 {
				t.Fatal(p, err)
			}
			r, err := l.c.Apply(context.Background(), p, false)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.NewReplacer("--size=30720\n", "--size=102400\n", "--size=20480\n", "--size=51200\n").Replace(ksSite)
			name := "/ks/site_" + ip(11) + ".cfg"
			if got := l.get(real + "/site_" + ip(11) + ".cfg"); got != "# kspart: source="+src+"\n"+want {
				t.Fatalf("사본 =\n%s", got)
			}
			if got := l.get(pxe); !strings.Contains(got, ":/acct/acct"+name) {
				t.Fatalf("PXE = %q", got)
			}
			if l.get(real+"/site.cfg") != ksSite {
				t.Fatal("원본이 바뀌었다")
			}
			if cmds := strings.Join(r.RestoreCommands(), "\n"); strings.Contains(cmds, "'/acct/acct/") {
				t.Fatalf("되돌리기 = %s", cmds)
			}
		})
	}
}

func TestKSPrefix(t *testing.T) {
	for p, want := range map[string]string{
		"/acct/acct/ks/a.cfg":                     "/user/acct/ks/a.cfg",
		"/acct/acct/a.cfg.bak-20261230000000":     "/user/acct/a.cfg.bak-20261230000000",
		"/user/acct/a.cfg":                        "/user/acct/a.cfg",
		"/acct/other/a.cfg":                       "/acct/other/a.cfg",
		"/var/lib/tftpboot/pxelinux.cfg/C0000201": "/var/lib/tftpboot/pxelinux.cfg/C0000201",
		"/tftp/tftp/grub.cfg-C0000201":            "/tftp/tftp/grub.cfg-C0000201",
	} {
		if got := RealPath(p); got != want {
			t.Errorf("RealPath(%s) = %s", p, got)
		}
	}
	for _, p := range []string{"/acct/other/a.cfg", "/acct/a.cfg", "/acct/acct/../a.cfg", "/../../a.cfg", "/a b/a b/a.cfg", "acct/acct/a.cfg"} {
		if SafeKSPath(p) {
			t.Error("받아들임:", p)
		}
	}
	// 다루지 않는 모양이면 PXE 파일에 적힌 값을 보여 준다
	_, err := ScanPXE([]byte("append initrd=i ks=nfs:srv:/acct/other/a.cfg\n"))
	if err == nil || !strings.Contains(err.Error(), "nfs:srv:/acct/other/a.cfg") {
		t.Fatal(err)
	}
	// 경로 중간의 /계정/계정/ 은 확실하지 않으므로 거부한다
	if _, err := ScanPXE([]byte("append ks=nfs:srv:/export/acct/acct/a.cfg\n")); err == nil {
		t.Fatal("경로 중간을 받아들임")
	}
	// /a/a/ 모양의 커널 경로는 kickstart 가 아니다
	p, err := ScanPXE([]byte("kernel /img/img/vmlinuz\nappend initrd=/img/img/initrd.img ks=nfs:srv:/acct/acct/a.cfg\n"))
	if err != nil || p.Path != "/acct/acct/a.cfg" {
		t.Fatal(p, err)
	}
	if n := PathNote("/user/x/a.cfg", "/acct/acct/a.cfg", "/acct/acct/b.cfg"); n != "PXE 파일의 /acct/acct/ 는 실제 파일 /user/acct/ 입니다" {
		t.Fatal(n)
	}
}

// 같은 파일을 /user/계정 과 /계정/계정 두 가지로 가리키면 사본을 두 번 쓰게 되므로 아무것도 만들지 않는다.
func TestPlanCopiesBothForms(t *testing.T) {
	h := Host{Name: "h1"}
	_, err := PlanCopies([]Target{{h, "/user/acct/a.cfg"}, {h, "/acct/acct/a.cfg"}})
	if err == nil || !strings.Contains(err.Error(), "두 가지 경로") {
		t.Fatal(err)
	}
}
