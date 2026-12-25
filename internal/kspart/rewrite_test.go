package kspart

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const ksSrc = "/user/ks/rhel8.cfg"

const ksOrig = `#version=RHEL8
text
ignoredisk --only-use=sda
clearpart --all --initlabel --drives=sda
bootloader --location=mbr --boot-drive=sda --append="crashkernel=auto"
# part /old --size=1
part biosboot --fstype=biosboot --size=1 --ondisk=sda
part /boot --fstype="xfs" --size=500 --ondisk=sda --asprimary
part swap --fstype=swap --size 16384 --ondisk=sda
part /  --fstype=ext4   --size=30720 --ondisk=sda --label=root # 루트
part /var --fstype=ext4 --size=20480 --ondisk=sda
part /tmp --fstype=ext4 --size=1 --grow --ondisk=sda
%packages
@core
%end
%post
part of the script
%unknown stays
%end
reboot
`

const header = "# kspart: source=" + ksSrc + "\n"

func mustKS(t *testing.T, s string) *Kickstart {
	t.Helper()
	ks, err := ParseKickstart([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return ks
}

func keep(ks *Kickstart) Layout { return Layout{Parts: ks.Parts, Disk: ks.Disk} }

func rewrite(t *testing.T, s string, lay Layout) string {
	t.Helper()
	in := []byte(s)
	r, err := RewriteKickstart(in, ksSrc, lay)
	if err != nil {
		t.Fatal(err)
	}
	if string(in) != s {
		t.Fatal("입력이 바뀌었다")
	}
	return string(r.Data)
}

func eq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func isRefuse(err error) bool {
	var r *RefuseError
	return errors.As(err, &r)
}

func TestParseKickstart(t *testing.T) {
	ks := mustKS(t, ksOrig)
	want := []Part{
		{"/boot", 500, false, "sda"}, {"/", 30720, false, "sda"},
		{"/var", 20480, false, "sda"}, {"/tmp", 1, true, "sda"},
	}
	if !reflect.DeepEqual(ks.Parts, want) {
		t.Errorf("Parts = %v", ks.Parts)
	}
	if ks.Disk != "sda" || !reflect.DeepEqual(ks.SwapMiB, []int64{16384}) || ks.SwapAuto {
		t.Errorf("disk %q swap %v auto %v", ks.Disk, ks.SwapMiB, ks.SwapAuto)
	}
	if len(ks.Kept) != 1 || !strings.HasPrefix(ks.Kept[0], "part biosboot") {
		t.Errorf("Kept = %q", ks.Kept)
	}
}

// 표가 그대로면 머리 주석 말고는 한 바이트도 바뀌지 않는다.
func TestRewriteKickstartIdentity(t *testing.T) {
	crlf := strings.ReplaceAll(ksOrig, "\n", "\r\n")
	crlfHeader := strings.ReplaceAll(header, "\n", "\r\n")
	mixed := strings.Replace(ksOrig, "sda\n", "sda\r\n", 2)
	noEOL := strings.TrimSuffix(ksOrig, "\n")
	euckr := strings.Replace(ksOrig, "# 루트", "# \xb7\xe7\xc6\xae", 1)
	for _, c := range []struct{ in, want string }{
		{ksOrig, header + ksOrig}, {crlf, crlfHeader + crlf}, {mixed, header + mixed},
		{noEOL, header + noEOL}, {euckr, header + euckr},
		{header + ksOrig, header + ksOrig}, // 머리 주석을 겹쳐 쓰지 않는다
	} {
		eq(t, rewrite(t, c.in, keep(mustKS(t, c.in))), c.want)
	}
}

func TestRewriteKickstartEdit(t *testing.T) {
	ks := mustKS(t, ksOrig)
	lay := Layout{Disk: "sda", Swap: Swap{SwapSet, 200 * 1024}, Parts: []Part{
		{"/boot", 1024, false, "sda"}, {"/", 0, true, "sda"},
		{"/boot/efi", 500, false, "sda"}, {"/data", 10240, false, ""},
	}}
	want := header + ksOrig
	for _, r := range [][2]string{
		{"--size=500", "--size=1024"},
		{"--size 16384", "--size 102400"},
		{"--size=30720 --ondisk=sda --label=root #", "--size=1 --ondisk=sda --label=root --grow #"},
		{"part /var --fstype=ext4 --size=20480 --ondisk=sda\n", ""},
		{"part /tmp --fstype=ext4 --size=1 --grow --ondisk=sda\n",
			"part /boot/efi --fstype=efi --size=500 --ondisk=sda\n" +
				"part /data --fstype=ext4 --size=10240 --ondisk=sda\n" +
				"part swap --fstype=swap --size=102400 --ondisk=sda\n"},
	} {
		if !strings.Contains(want, r[0]) {
			t.Fatal(r[0])
		}
		want = strings.Replace(want, r[0], r[1], 1)
	}
	eq(t, rewrite(t, ksOrig, lay), want)
	crlf := strings.ReplaceAll(ksOrig, "\n", "\r\n")
	eq(t, rewrite(t, crlf, lay), strings.ReplaceAll(want, "\n", "\r\n"))

	got := rewrite(t, ksOrig, Layout{Parts: RootOnly(ks.Parts), Swap: Swap{Mode: SwapRemove}})
	for _, bad := range []string{"part /var", "part /tmp", "part swap"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s 가 남았다", bad)
		}
	}
}

// 마지막 줄이 part 이고 줄바꿈이 없는 파일.
func TestRewriteKickstartNoFinalNewline(t *testing.T) {
	src := "part / --size=1000\npart /tmp --size=1 --grow"
	got := rewrite(t, src, Layout{Parts: []Part{{"/", 1000, false, ""}, {"/tmp", 0, true, ""}, {"/x", 2000, false, ""}}})
	eq(t, got, header+"part / --size=1000\npart /tmp --size=1 --grow\npart /x --size=2000")
	got = rewrite(t, src, Layout{Parts: []Part{{"/", 0, true, ""}}})
	eq(t, got, header+"part / --size=1 --grow")
	// 끝의 --grow 를 지우면서 같은 자리에 --ondisk 를 붙인다
	got = rewrite(t, src, Layout{Disk: "sdb", Parts: []Part{{"/", 0, true, ""}, {"/tmp", 3000, false, ""}}})
	eq(t, got, header+"part / --size=1 --grow --ondisk=sdb\npart /tmp --size=3000 --ondisk=sdb")
}

func TestRewriteKickstartMaxsize(t *testing.T) {
	src := "partition / --size=1000 --grow --maxsize=5000 --ondrive=/dev/sda\npart /tmp --size=1 --grow --ondrive=sda\n"
	ks := mustKS(t, src)
	if ks.Parts[0].Rest || ks.Parts[0].SizeMiB != 5000 || ks.Disk != "sda" {
		t.Fatalf("%+v", ks)
	}
	eq(t, rewrite(t, src, keep(ks)), header+src)
	ks.Parts[0].SizeMiB = 6000
	eq(t, rewrite(t, src, keep(ks)), header+strings.Replace(src, "--size=1000 --grow --maxsize=5000", "--size=6000", 1))
}

func TestRewriteKickstartDisk(t *testing.T) {
	ks := mustKS(t, ksOrig)
	for i := range ks.Parts {
		ks.Parts[i].Disk = "nvme0n1"
	}
	ks.Disk = "nvme0n1"
	eq(t, rewrite(t, ksOrig, keep(ks)), header+strings.ReplaceAll(ksOrig, "sda", "nvme0n1"))

	list := "ignoredisk --only-use=sda,sdb\nbootloader --driveorder=sda,sdb\npart / --size=1 --grow --ondisk=sda\n"
	lay := Layout{Disk: "sdb", Parts: []Part{{"/", 0, true, "sdb"}}}
	eq(t, rewrite(t, list, lay), header+"ignoredisk --only-use=sdb\nbootloader --driveorder=sdb\npart / --size=1 --grow --ondisk=sdb\n")

	root := "part / --size=1 --grow --ondisk=sda\n"
	for _, bad := range []string{
		"ignoredisk --drives=sdb\n" + root,
		"ignoredisk --only-use=sdc\n" + root,
		"ignoredisk --only-use=disk/by-id/x\n" + root,
		"clearpart --drives=sdc\n" + root,
		"clearpart --list=sda1,sda2\n" + root,
		"bootloader --boot-drive=sdc\n" + root,
		root + "part /data --size=100 --ondisk=sdb\n",
		root + "part /data --onpart=sdb1 --noformat\n",
		"%pre\ndd if=/dev/zero of=/dev/sda count=1\n%end\n" + root,
	} {
		if _, err := RewriteKickstart([]byte(bad), ksSrc, lay); err == nil {
			t.Errorf("오류가 나야 함:\n%s", bad)
		}
	}
	r, err := RewriteKickstart([]byte("clearpart --all\n"+root+"%post\nsmartctl /dev/sda\n%end\n"), ksSrc, lay)
	if err != nil || len(r.Warnings) != 2 {
		t.Errorf("경고 2개가 나와야 함: %v %v", r, err)
	}
}

func TestKickstartOtherDiskKept(t *testing.T) {
	src := "part / --size=1 --grow --ondisk=sda\npart /data --size=100 --grow --ondisk=sdb\npart /old --onpart=sdc1 --noformat\n"
	ks := mustKS(t, src)
	if len(ks.Parts) != 1 || len(ks.Kept) != 2 {
		t.Fatalf("%+v", ks)
	}
	eq(t, rewrite(t, src, keep(ks)), header+src)
	ks.Parts = append(ks.Parts, Part{"/data", 1000, false, ""})
	if _, err := RewriteKickstart([]byte(src), ksSrc, keep(ks)); err == nil {
		t.Error("유지하는 줄과 같은 마운트는 오류여야 함")
	}
}

func TestParseKickstartRefuse(t *testing.T) {
	root := "part / --size=1 --grow --ondisk=sda\n"
	for name, s := range map[string]string{
		"part 없음":        "text\n",
		"빈 파일":           "",
		"/ 없음":           "part /boot --size=500\n",
		"include":        root + "%include /tmp/part.ks\n",
		"섹션 안 include":   root + "%packages\n%include /tmp/p\n%end\n",
		"ksappend":       root + "%ksappend http://192.0.2.1/x\n",
		"pre part":       "%pre\necho \"part / --size=1\" > /tmp/x\n%end\n" + root,
		"pre parted":     "%pre\nparted -s /dev/sda mklabel gpt\n%end\n" + root,
		"end 없음":         root + "%post\necho\n",
		"end 없이 다음 섹션":   root + "%post\necho\n%packages\n%end\n",
		"모르는 섹션":         root + "%foo\n%end\n",
		"autopart":       root + "autopart\n",
		"reqpart":        root + "reqpart\n",
		"lvm":            root + "part pv.01 --size=1\nvolgroup vg pv.01\n",
		"raid":           root + "part raid.01 --size=1\n",
		"btrfs":          root + "part btrfs.01 --size=1\n",
		"logvol":         root + "logvol /x --vgname=vg --name=x --size=1\n",
		"모르는 옵션":         "part / --size=1 --grow --percent=3\n",
		"옵션 두 번":         "part / --size=1 --size=2\n",
		"크기 없음":          "part / --ondisk=sda\n",
		"크기 숫자 아님":       "part / --size=10G\n",
		"크기 0":           "part / --size=0\n",
		"값 없음":           "part / --grow --size\n",
		"마운트 두 번":        root + root,
		"마운트 여러 개":       "part / /x --size=1\n",
		"따옴표":            "part / --size=1 --label=\"x\n",
		"줄 이음":           "part / --size=1 \\\n --grow\n",
		"다른 명령 줄 이음":     root + "bootloader \\\n --location=mbr\n",
		"by-id":          "part / --size=1 --ondisk=disk/by-id/x\n",
		"onpart 같은 디스크":  root + "part /x --onpart=sda3\n",
		"/ 만 디스크 없음":     "part / --size=1\npart /x --size=1 --ondisk=sda\n",
		"다른 디스크 swap":    root + "part swap --size=1 --ondisk=sdb\n",
		"BOM":            "\ufeff" + root,
		"NUL":            root + "\x00",
		"단어 중간 #":        "part / --size=1#x\n",
		"CR 만":           "text\rpart / --size=1\n",
		"템플릿":            "{% if x %}\n" + root,
		"머리 주석 깨짐":       "# kspart: source=/etc/passwd\n" + root,
		"머리 주석 두 개":      header + header + root,
		"None swap":      root + "part None --fstype=swap --size=1\n",
		"noformat 만":     "part / --size=1 --noformat\n",
		"fstype lvmpv 행": root + "part None --fstype=lvmpv --size=1\n",
	} {
		if ks, err := ParseKickstart([]byte(s)); !isRefuse(err) {
			t.Errorf("%s: RefuseError 가 나야 함: %+v, %v", name, ks, err)
		}
	}
}

func TestRewriteKickstartBadLayout(t *testing.T) {
	ok := []Part{{"/", 0, true, "sda"}}
	for name, lay := range map[string]Layout{
		"/ 없음":        {Parts: []Part{{"/tmp", 0, true, ""}}},
		"나머지 없음":      {Parts: []Part{{"/", 1000, false, ""}}},
		"나머지 둘":       {Parts: []Part{{"/", 0, true, ""}, {"/x", 0, true, ""}}},
		"마운트 중복":      {Parts: append([]Part{{"/", 1000, false, ""}}, ok...)},
		"마운트 글자":      {Parts: append([]Part{{"/a b", 1000, false, ""}}, ok...)},
		"마운트 //":      {Parts: append([]Part{{"/a//b", 1000, false, ""}}, ok...)},
		"마운트 ..":      {Parts: append([]Part{{"/a/../b", 1000, false, ""}}, ok...)},
		"/etc":        {Parts: append([]Part{{"/etc", 1000, false, ""}}, ok...)},
		"작은 크기":       {Parts: append([]Part{{"/tmp", 1, false, ""}}, ok...)},
		"음수":          {Parts: append([]Part{{"/tmp", -5, false, ""}}, ok...)},
		"다른 디스크 행":    {Disk: "sda", Parts: []Part{{"/", 0, true, "sdb"}}},
		"디스크 이름":      {Disk: "sda x", Parts: []Part{{"/", 0, true, ""}}},
		"파티션을 디스크로":   {Disk: "sda1", Parts: []Part{{"/", 0, true, ""}}},
		"swap 크기 없음":  {Parts: ok, Swap: Swap{Mode: SwapSet}},
		"swap 모드 잘못됨": {Parts: ok, Swap: Swap{Mode: 9}},
	} {
		r, err := RewriteKickstart([]byte(ksOrig), ksSrc, lay)
		if err == nil || isRefuse(err) || r != nil {
			t.Errorf("%s: 입력 오류가 나야 함: %v", name, err)
		}
	}
	if _, err := RewriteKickstart([]byte(ksOrig), "/etc/x.cfg", Layout{Parts: ok}); err == nil {
		t.Error("source 경로가 잘못되면 오류여야 함")
	}
	if _, err := RewriteKickstart([]byte(header+ksOrig), "/user/ks/other.cfg", Layout{Parts: ok}); !isRefuse(err) {
		t.Error("머리 주석의 원본이 다르면 거부해야 함")
	}
}

func TestSwapAuto(t *testing.T) {
	src := "part / --size=1 --grow\npart swap --recommended\n"
	ks := mustKS(t, src)
	if !ks.SwapAuto {
		t.Fatal("SwapAuto")
	}
	lay := keep(ks)
	eq(t, rewrite(t, src, lay), header+src)
	lay.Swap = Swap{SwapSet, 1024}
	eq(t, rewrite(t, src, lay), header+"part / --size=1 --grow\npart swap --size=1024\n")
}

func TestOriginalPath(t *testing.T) {
	for _, c := range []struct{ path, data, want string }{
		{ksSrc, ksOrig, ksSrc},
		{"/user/ks/rhel8_node01.cfg", header + ksOrig, ksSrc},
		{"/user/ks/rhel8_node01.cfg", "text\n" + header, "/user/ks/rhel8_node01.cfg"}, // 앞 주석 묶음에서만 본다
	} {
		if got, err := OriginalPath(c.path, []byte(c.data)); err != nil || got != c.want {
			t.Errorf("%s: %q %v", c.path, got, err)
		}
	}
	for _, d := range []string{"# kspart: source=/user/../x.cfg\n", "# kspart: src=x\n", header} {
		if _, err := OriginalPath(ksSrc, []byte(d)); err == nil {
			t.Errorf("%q: 오류여야 함", d)
		}
	}
}

func TestSafeKSPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/user/a.cfg": true, "/user/x-1/a_b+c.v2.cfg": true,
		"/user/.cfg": false, "/user/a/.cfg": false, "/user/a.ks": false, "/usr/a.cfg": false, "user/a.cfg": false,
		"/user/../a.cfg": false, "/user/a//b.cfg": false, "/user/./b.cfg": false, "/user/a b.cfg": false,
		"/user/a$x.cfg": false, "/user/a'.cfg": false, "/user/a.cfg\n": false, "/user/가.cfg": false,
	} {
		if SafeKSPath(p) != want {
			t.Errorf("%q: %v 여야 함", p, want)
		}
	}
}

const grubSrc = `set default=0
# linuxefi /old inst.ks=nfs:192.0.2.1:/user/old.cfg
menuentry 'install' {
	linuxefi r8/vmlinuz inst.repo=nfs:192.0.2.1:/user/iso/r8 inst.ks=nfs:192.0.2.1:/user/ks/rhel8.cfg ip=dhcp
	initrdefi r8/initrd.img
}
menuentry 'text' {
	linuxefi r8/vmlinuz "ks=nfs:nfsvers=3:${srv}:/user/ks/rhel8.cfg" modprobe.blacklist=nouveau,mlx4_core inst.text
}
`

const pxeSrc = "default linux\r\nlabel linux\r\n  kernel r8/vmlinuz\r\n  APPEND initrd=r8/initrd.img ks=/user/ks/rhel8.cfg"

func TestRewritePXE(t *testing.T) {
	const dst = "/user/ks/rhel8_node01.cfg"
	sub := func(s string) string {
		return strings.ReplaceAll(s, ksSrc, dst)
	}
	run := func(in string, mods []string) string {
		t.Helper()
		r, err := RewritePXE([]byte(in), dst, mods)
		if err != nil {
			t.Fatal(err)
		}
		return string(r.Data)
	}
	p, err := ScanPXE([]byte(grubSrc))
	if err != nil || p.Path != ksSrc {
		t.Fatalf("%+v %v", p, err)
	}
	eq(t, run(grubSrc, nil), sub(grubSrc))
	eq(t, run(pxeSrc, nil), sub(pxeSrc))
	want := strings.Replace(sub(grubSrc), dst+" ip", dst+" modprobe.blacklist=nouveau,mlx4-core,ast ip", 1)
	want = strings.Replace(want, "nouveau,mlx4_core inst", "nouveau,mlx4_core,ast inst", 1)
	got := run(grubSrc, []string{"nouveau", "mlx4-core", "ast"}) // - 와 _ 는 같은 모듈
	eq(t, got, want)
	eq(t, run(got, []string{"ast"}), got) // 다시 해도 그대로
	eq(t, run(pxeSrc, []string{"a"}), sub(pxeSrc)+" modprobe.blacklist=a")
	eq(t, run("append ks=/user/a.cfg modprobe.blacklist= x\n", []string{"a", "b"}), "append ks="+dst+" modprobe.blacklist=a,b x\n")
	eq(t, run("append ks=/user/a.cfg rd.driver.blacklist=q\n", []string{"a"}), "append ks="+dst+" modprobe.blacklist=a rd.driver.blacklist=q\n")

	p, err = ScanPXE([]byte("append ks=/user/a.cfg\nappend ks=http://192.0.2.1/x.ks\n"))
	if err != nil || len(p.Warnings) != 1 {
		t.Errorf("바꾸지 않는 kickstart 경고: %+v %v", p, err)
	}
}

func TestPXERefuse(t *testing.T) {
	for _, s := range []string{
		"",
		"default linux\n",
		"# append ks=/user/a.cfg\n",
		"append ks=/user/a.cfg\nappend ks=/user/b.cfg\n",
		"append ks=http://192.0.2.1/user/a.cfg\n",
		"append ks=hd:sda1:/user/a.cfg\n",
		"append ks=nfs:h:/data/user/a.cfg\n",
		"append ks=/user/a.cfg.bak\n",
		"append ks=/user/a.cfg;x\n",
		"append ks=/user/../a.cfg\n",
		"append ks=/user/a$x.cfg\n",
		"append ks=/user/가.cfg\n",
		"append ks=/user/a.cfg \\\n x\n",
		"append x \\\n ks=/user/a.cfg\n",
		"append \"ks=/user/a.cfg x\"\n",
		"append \"ks=/user/a.cfg\n",
		"append x # ks=/user/a.cfg\n",
		"set ks=/user/a.cfg\nlinux v inst.ks=$ks\n",
		"configfile /user/a.cfg\n",
		"append ks=/user/a.cfg\n\x00",
		"append ks=/user/a.cfg modprobe.blacklist=\"a\"\n",
	} {
		if p, err := ScanPXE([]byte(s)); !isRefuse(err) {
			t.Errorf("%q: 거부해야 함: %+v %v", s, p, err)
		}
		if r, err := RewritePXE([]byte(s), "/user/n.cfg", []string{"b"}); err == nil || r != nil {
			t.Errorf("%q: 바꾸지 않아야 함", s)
		}
	}
	for _, c := range []struct {
		path string
		mods []string
	}{{"/tmp/a.cfg", nil}, {"/user/a.cfg", []string{"a b"}}, {"/user/a.cfg", []string{""}}} {
		if _, err := RewritePXE([]byte("append ks=/user/a.cfg\n"), c.path, c.mods); err == nil || isRefuse(err) {
			t.Errorf("%v: 입력 오류여야 함: %v", c, err)
		}
	}
}

func TestPlanCopies(t *testing.T) {
	a, b := "/user/a.cfg", "/user/x/b.cfg"
	got, err := PlanCopies([]Target{
		{Host{"n3", "web"}, a}, {Host{"n1", "db"}, a}, {Host{"n2", "web"}, b},
		{Host{"n4", "web"}, a}, {Host{"n5", ""}, a}, {Host{"n3", "web"}, a}, {Host{"n6", ""}, a},
	})
	want := []Copy{
		{"web", a, "/user/a_n3.cfg", []string{"n3", "n4"}},
		{"db", a, "/user/a_n1.cfg", []string{"n1"}},
		{"web", b, "/user/x/b_n2.cfg", []string{"n2"}},
		{"", a, "/user/a_n5.cfg", []string{"n5", "n6"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for name, in := range map[string][]Target{
		"사본 이름 겹침":      {{Host{"b_c", ""}, "/user/a.cfg"}, {Host{"c", ""}, "/user/a_b.cfg"}},
		"사본이 다른 원본과 같음": {{Host{"n1", ""}, a}, {Host{"n2", ""}, "/user/a_n1.cfg"}},
		"경로":            {{Host{"n1", ""}, "/etc/a.cfg"}},
		"호스트":           {{Host{"n/1", ""}, a}},
	} {
		if got, err := PlanCopies(in); err == nil {
			t.Errorf("%s: 오류여야 함: %v", name, got)
		}
	}
}

func TestDiffLines(t *testing.T) {
	got := DiffLines([]byte("a\r\nb\nc\nd"), []byte("h\na\r\nx\nc\nd"))
	want := []DiffLine{{'+', 1, "h"}, {'-', 2, "b"}, {'+', 3, "x"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if got := DiffLines([]byte("a\n"), []byte("a\n")); got != nil {
		t.Errorf("같은 내용: %v", got)
	}
}

// pykickstart 는 이런 문자에서도 줄을 나누므로 스크립트 안에 있어도 거부한다.
func TestParseKickstartOddLineBreaks(t *testing.T) {
	for _, c := range []string{"\r", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", "\u2028", "\u2029"} {
		s := "part / --size=1 --grow\n%post\necho x" + c + "%end\n%end\n"
		if _, err := ParseKickstart([]byte(s)); !isRefuse(err) {
			t.Errorf("%q: 거부해야 함: %v", c, err)
		}
	}
}

func TestPXEFiles(t *testing.T) {
	uefi, legacy, err := PXEFiles("/var/lib/tftpboot/", "192.0.2.10")
	if err != nil || uefi != "/var/lib/tftpboot/grub.cfg-C000020A" || legacy != "/var/lib/tftpboot/pxelinux.cfg/C000020A" {
		t.Errorf("%q %q %v", uefi, legacy, err)
	}
	for _, ip := range []string{"", "192.0.2", "192.0.2.256", "2001:db8::1", "::ffff:192.0.2.1", "192.0.2.1 x"} {
		if _, err := HexIP(ip); err == nil {
			t.Errorf("%q: 오류여야 함", ip)
		}
	}
}
