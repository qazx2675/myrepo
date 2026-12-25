package kspart

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseHosts(t *testing.T) {
	in := "\ufeff# 머리 주석\n\nnode01 data\nnode02\tweb # 뒤 주석\r\nsrv[09-11] db\nalone\nnode01 data\nh[1,3]x#c\n"
	got, err := ParseHosts(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Host{
		{"node01", "data"}, {"node02", "web"},
		{"srv09", "db"}, {"srv10", "db"}, {"srv11", "db"},
		{"alone", ""}, {"h1x", ""}, {"h3x", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseHostsErrors(t *testing.T) {
	for _, in := range []string{
		"node01 data web",    // 태그는 한 단어
		"-oProxyCommand=x a", // '-' 로 시작
		"node01;reboot",
		"root@node01",
		"a,b tag",
		"노드01",
		"node[01-05 tag",
		"node[,] tag",
		"node[-x] a b",
		"h[-,a$]",
		"node01 a\nnode01 b",
		"node01 a\nnode01",
		"node[01-03] a\nnode02 b",
		"node01 \x1b[31m",
	} {
		if got, err := ParseHosts(strings.NewReader(in)); err == nil {
			t.Errorf("%q: 오류가 나야 함, got %v", in, got)
		}
	}
	_, err := ParseHosts(strings.NewReader("node01 a\n\nnode01 b\n"))
	if err == nil || !strings.Contains(err.Error(), "3") {
		t.Errorf("줄 번호가 있어야 함: %v", err)
	}
}

func TestRoundSize(t *testing.T) {
	for _, c := range []struct{ in, want int64 }{
		{495, 500}, {477, 500}, {1014, 1024}, {977, 1024},
		{460, 500}, // 정확히 8 % 작음
		{459, 459},
		{515, 500}, // 정확히 3 % 큼
		{516, 516},
		{943, 1024}, {942, 1000}, // 1G 의 8 % 밖이면 100M 단위
		{930, 1000}, {9626, 10240}, // 가까운 배수가 아니어도 8 % 안이면 맞춘다
		{940, 1000},
		{1054, 1024}, // 2.9 % 큼
		{1055, 1055},
		{1536, 1536},
		{1946, 2048},
		{51200, 51200},
		{1887437, 1887232}, // 1.8T: 가장 가까운 1G
		{50, 50}, {0, 0},
	} {
		if got := RoundSize(c.in); got != c.want {
			t.Errorf("RoundSize(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

const dfSample = `[root@src ~]# df -h
Filesystem      Size  Used Avail Use% Mounted on
devtmpfs         63G     0   63G   0% /dev
tmpfs            63G     0   63G   0% /dev/shm
/dev/sda3        50G  3.0G   48G   6% /
/dev/sda1      1014M  200M  815M  20% /boot
/dev/sda2       495M  5.0M  490M   1% /boot/efi
/dev/sda5        20G  1.0G   19G   5% /var
/dev/sda6       9.8G   37M  9.3G   1% /tmp
/dev/sdb1       1.8T   10G  1.8T   1% /data
nfs01:/export   1.0T  1.0G  1.0T   1% /user
/dev/loop0      4.0G  4.0G     0 100% /mnt/iso
/dev/mapper/rhel-home
                 30G  1.0G   29G   4% /home
`

func TestParseDF(t *testing.T) {
	orig := []Part{
		{Mount: "/", SizeMiB: 1, Rest: true, Disk: "vda"},
		{Mount: "/var", SizeMiB: 20000, Disk: "vda"},
	}
	got, err := ParseDF(dfSample, orig, "", "vda")
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Mount: "/", SizeMiB: 51200, Disk: "vda"},
		{Mount: "/boot", SizeMiB: 1024, Disk: "vda"},
		{Mount: "/boot/efi", SizeMiB: 500, Disk: "vda"},
		{Mount: "/var", SizeMiB: 20000, Disk: "vda"}, // 규칙 6: 원본 값
		{Mount: "/tmp", SizeMiB: 10240, Rest: true, Disk: "vda"},
	}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Fatalf("parts = %+v\nwant %+v", got.Parts, want)
	}
	if got.Disk != "sda" || !reflect.DeepEqual(got.Disks, []string{"sda", "sdb"}) {
		t.Errorf("disk=%q disks=%v", got.Disk, got.Disks)
	}
	if !reflect.DeepEqual(got.Mapper, []string{"/dev/mapper/rhel-home"}) {
		t.Errorf("mapper=%v", got.Mapper)
	}
	wantIgn := []string{"devtmpfs", "tmpfs", "nfs01:/export", "/dev/loop0"}
	if !reflect.DeepEqual(got.Ignored, wantIgn) {
		t.Errorf("ignored=%v", got.Ignored)
	}
}

func TestParseDFSelectDiskKeepsBoot(t *testing.T) {
	orig := []Part{
		{Mount: "/boot", SizeMiB: 1024, Disk: "sda"},
		{Mount: "/boot/efi", SizeMiB: 200, Disk: "sda"},
		{Mount: "/", SizeMiB: 1, Rest: true, Disk: "sda"},
	}
	got, err := ParseDF(dfSample, orig, "sdb", "vdb")
	if err != nil {
		t.Fatal(err)
	}
	want := []Part{
		{Mount: "/data", SizeMiB: 1887232, Rest: true, Disk: "vdb"}, // /tmp 없음: 가장 큰 행
		{Mount: "/boot", SizeMiB: 1024, Disk: "vdb"},                // 규칙 9
		{Mount: "/boot/efi", SizeMiB: 200, Disk: "vdb"},
	}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Fatalf("parts = %+v\nwant %+v", got.Parts, want)
	}
	if _, err := ParseDF(dfSample, orig, "sdz", "vdb"); err == nil {
		t.Error("없는 디스크는 오류")
	}
}

func TestParseDFDiskOrder(t *testing.T) {
	in := `/dev/nvme10n1p1 10G 1G 9G 10% /a
/dev/nvme2n1p3  10G 1G 9G 10% /b
/dev/nvme2n1    10G 1G 9G 10% /c
/dev/sdaa1      10G 1G 9G 10% /d
/dev/sdb12      10G 1G 9G 10% /e
/dev/vda1       10G 1G 9G 10% /f
/dev/hda1       10G 1G 9G 10% /g
`
	got, err := ParseDF(in, nil, "", "sda")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sdb", "sdaa", "hda", "vda", "nvme2n1", "nvme10n1"}
	if !reflect.DeepEqual(got.Disks, want) {
		t.Errorf("disks=%v, want %v", got.Disks, want)
	}
	got, err = ParseDF(in, nil, "nvme2n1", "sda")
	if err != nil || len(got.Parts) != 2 {
		t.Errorf("nvme 파티션 2개: %+v %v", got, err)
	}
}

func TestParseDFTypeColumnAndBadMount(t *testing.T) {
	in := `Filesystem     Type  Size  Used Avail Use% Mounted on
/dev/sda1      xfs   1.0G  200M  815M  20% /boot
/dev/sda2      xfs    10G    1G    9G  10% /mnt/my disk
/dev/sda3      ext4   10G    1G    9G  10% /x;y
`
	got, err := ParseDF(in, nil, "", "sda")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Parts) != 1 || got.Parts[0].Mount != "/boot" || got.Parts[0].SizeMiB != 1024 {
		t.Errorf("parts=%+v", got.Parts)
	}
	if !reflect.DeepEqual(got.BadMounts, []string{"/mnt/my disk", "/x;y"}) {
		t.Errorf("bad=%q", got.BadMounts)
	}
}

func TestParseDFErrors(t *testing.T) {
	for _, in := range []string{
		"",
		"tmpfs 63G 0 63G 0% /dev/shm\n",
		"/dev/sda1 1038336 204800 833536 20% /boot\n", // -h 가 아님
		"Filesystem Inodes IUsed IFree IUse% Mounted on\n/dev/sda1 512K 1K 511K 1% /boot\n",
	} {
		if got, err := ParseDF(in, nil, "", "sda"); err == nil {
			t.Errorf("%q: 오류가 나야 함, got %+v", in, got)
		}
	}
}

func TestParseSwap(t *testing.T) {
	const g = 1024
	keep := Swap{Mode: SwapKeep}
	rm := Swap{Mode: SwapRemove}
	set := func(n int64) Swap { return Swap{Mode: SwapSet, SizeMiB: n * g} }
	for _, c := range []struct {
		in   string
		want Swap
	}{
		{"", keep}, {"  \n", keep},
		{"0", rm}, {"0B", rm}, {"0Gi", rm},
		{"16", set(16)}, {"16Gi", set(16)}, {"16G", set(16)}, {"16g", set(16)},
		{"1Ti", set(1024)}, {"1.5T", set(1536)}, {"4.0Gi", set(4)}, {"15.6G", set(16)},
		{"512Mi", set(1)},
		{"98", set(100)}, {"97", set(97)}, {"102", set(100)}, {"103", set(103)},
		{"199Gi", set(200)}, {"2", set(2)},
		{"Swap:          255Gi        0B       255Gi", set(255)},
		{"       total used free\nMem: 503Gi 1Gi 500Gi 0B 1Gi 499Gi\nSwap: 199Gi 0B 199Gi\n", set(200)},
		{"Swap:            0B          0B          0B", rm},
	} {
		got, err := ParseSwap(c.in)
		if err != nil || got != c.want {
			t.Errorf("ParseSwap(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"abc", "-1", "inf", "NaN", "0x10", "1e9", "16K", "100Mi", "99999999T", "Mem: 1Gi 0B 1Gi", "16 32", "Swap:"} {
		if got, err := ParseSwap(in); err == nil {
			t.Errorf("%q: 오류가 나야 함, got %+v", in, got)
		}
	}
}

func TestSplitSwap(t *testing.T) {
	const g = 1024
	for _, c := range []struct {
		in   int64
		want []int64
	}{
		{0, nil},
		{16 * g, []int64{16 * g}},
		{100 * g, []int64{100 * g}},
		{250 * g, []int64{100 * g, 100 * g, 50 * g}},
	} {
		if got := SplitSwap(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitSwap(%d) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseBlacklist(t *testing.T) {
	got, err := ParseBlacklist(" nouveau, mlx5_core,,i2c-piix4 ,nouveau")
	if err != nil || !reflect.DeepEqual(got, []string{"nouveau", "mlx5_core", "i2c-piix4"}) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, in := range []string{"", "  ", " , "} {
		if got, err := ParseBlacklist(in); err != nil || got != nil {
			t.Errorf("%q: got %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"a b", "a;reboot", "a.ko", "$(id)", "모듈", "ok,bad!"} {
		if got, err := ParseBlacklist(in); err == nil {
			t.Errorf("%q: 오류가 나야 함, got %v", in, got)
		}
	}
}
