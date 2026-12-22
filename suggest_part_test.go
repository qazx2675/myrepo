package main

import (
	"os/exec"
	"strings"
	"testing"
)

const sgPDF = `Filesystem                  Size  Used Avail Use% Mounted on
devtmpfs                     32G     0   32G   0% /dev
tmpfs                        32G  9.8M   32G   1% /run
/dev/mapper/rhel-root        70G   53G   18G  75% /
/dev/sda1                  1014M  400M  615M  40% /boot
/dev/mapper/rhel-data       1.8T  1.8T     0 100% /data
`

// sgPSel makes a selection from pairs of line number and "left[selected]right" text. The brackets ⟦⟧ mark the area.
func sgPSel(t *testing.T, c Capture, shape Shape, marks ...any) Selection {
	t.Helper()
	s := Selection{Shape: shape}
	for i := 0; i < len(marks); i += 2 {
		line, m := marks[i].(int), marks[i+1].(string)
		a, b := strings.Index(m, "⟦"), strings.Index(m, "⟧")
		pre, in, post := m[:a], m[a+len("⟦"):b], m[b+len("⟧"):]
		at := strings.Index(c.Lines[line], pre+in+post)
		if at < 0 {
			t.Fatalf("%q is not in line %d: %q", pre+in+post, line, c.Lines[line])
		}
		s.Areas = append(s.Areas, Area{line, at + len(pre), at + len(pre) + len(in)})
	}
	return s
}

// sgPCheck runs every candidate in bash and in tcsh: both must print the output that the screen shows.
func sgPCheck(t *testing.T, c Capture, cs []Candidate) {
	t.Helper()
	sgTNoBang(t, cs)
	for _, x := range cs {
		for _, sh := range []string{"bash", "tcsh"} {
			if _, err := exec.LookPath(sh); err != nil {
				continue
			}
			cmd := exec.Command(sh, "-c", x.Filter)
			cmd.Stdin = strings.NewReader(string(c.Raw))
			out, err := cmd.CombinedOutput()
			if err != nil || strings.TrimSuffix(string(out), "\n") != x.Output {
				t.Errorf("%s: %s\n gives %q (%v)\n want %q", sh, x.Filter, out, err, x.Output)
			}
		}
	}
}

func TestSuggestPart(t *testing.T) {
	ip := `1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536
    inet 127.0.0.1/8 scope host lo
       valid_lft forever preferred_lft forever
2: ens160: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500
    inet 10.0.0.5/24 brd 10.0.0.255 scope global ens160
    inet 10.0.12.137/24 brd 10.0.12.255 scope global ens160
`
	logs := `Dec 22 10:01:02 node01 sshd[2211]: Accepted password for kim from 10.0.0.7 port 50222 ssh2
Dec 22 10:01:05 node01 kernel: Out of memory: Killed process 991 (java) total-vm:12kB
Dec 22 10:02:09 node01 systemd[1]: Started Session 12 of user kim.
Dec 22 10:03:44 node01 sshd[120455]: Failed password for lee from 10.0.0.112 port 4022 ssh2
`
	ls := `total 1204
-rw-r--r--. 1 root root    1204 Dec 20 10:01 app-1.2.3.tar.gz
-rw-r--r--. 1 root root 8812004 Dec 20 10:02 kernel-5.14.0.rpm
-rw-r--r--. 1 root root      12 Dec 20 10:03 notes.old.txt
`
	blkid := `/dev/sda1: UUID="aaaa-1111" BLOCK_SIZE="512" TYPE="xfs" PARTUUID="0f0f-01"
/dev/sda2: UUID="Bb2x-9" TYPE="LVM2_member" PARTUUID="0f0f-02"
/dev/sr0: BLOCK_SIZE="2048" UUID="2024-05" LABEL="RHEL 8 DVD" TYPE="iso9660"
`
	kv := `t=1 host=web01 used=75% rx=1200,tx=88
t=2 host=db01 zone=a used=9% rx=7,tx=1024
t=3 used=100% host=db02 rx=55,tx=6
`
	tree := `NAME        SIZE TYPE
sda         100G disk
├─sda1        1G part
└─sda2       99G part
  └─rhel-root 70G lvm
`
	csv := `name,ip,cpu,state
web01,10.0.0.11,75%,up
db01,10.0.0.112,8%,down
db02,10.0.0.13,100%,up
`
	for _, tc := range []struct {
		name, raw string
		shape     Shape
		sel       []any
		first     string // output of the first candidate
	}{
		{"percent of one row", sgPDF, ShapePart, []any{3, " ⟦75⟧%"}, "0\n1\n75\n40\n100"},
		{"size without unit", sgPDF, ShapePart, []any{3, " ⟦70⟧G"}, "32\n32\n70\n1014\n1.8"},
		{"decimal size", sgPDF, ShapePart, []any{2, " ⟦9.8⟧M"}, "0\n9.8\n53\n400\n1.8"},
		{"percent of all rows", sgPDF, ShapeColumn,
			[]any{1, " ⟦0⟧%", 2, " ⟦1⟧%", 3, " ⟦75⟧%", 4, " ⟦40⟧%", 5, " ⟦100⟧%"}, "0\n1\n75\n40\n100"},
		{"percent of two rows", sgPDF, ShapeColumn, []any{3, " ⟦75⟧%", 4, " ⟦40⟧%"}, "75\n40"},
		{"partition and percent", sgPDF, ShapeAreas, []any{3, "⟦/dev/mapper/rhel-root⟧", 3, " ⟦75⟧%"},
			"devtmpfs 0\ntmpfs 1\n/dev/mapper/rhel-root 75\n/dev/sda1 40\n/dev/mapper/rhel-data 100"},
		{"partition and percent, two rows", sgPDF, ShapeAreas,
			[]any{3, "⟦/dev/mapper/rhel-root⟧", 3, " ⟦75⟧%", 5, "⟦/dev/mapper/rhel-data⟧", 5, " ⟦100⟧%"},
			"/dev/mapper/rhel-root 75\n/dev/mapper/rhel-data 100"},
		{"partition and percent, all rows", sgPDF, ShapeAreas,
			[]any{1, "⟦devtmpfs⟧", 1, " ⟦0⟧%", 2, "⟦tmpfs⟧", 2, " ⟦1⟧%", 3, "⟦/dev/mapper/rhel-root⟧", 3, " ⟦75⟧%",
				4, "⟦/dev/sda1⟧", 4, " ⟦40⟧%", 5, "⟦/dev/mapper/rhel-data⟧", 5, " ⟦100⟧%"},
			"devtmpfs 0\ntmpfs 1\n/dev/mapper/rhel-root 75\n/dev/sda1 40\n/dev/mapper/rhel-data 100"},
		{"short name and percent", sgPDF, ShapeAreas, []any{3, "/dev/mapper/⟦rhel-root⟧", 3, " ⟦75⟧%"},
			"rhel-root 75\nsda1 40\nrhel-data 100"},
		{"two numbers with units", sgPDF, ShapeAreas, []any{3, " ⟦53⟧G", 3, " ⟦75⟧%"}, "0 0\n9.8 1\n53 75\n400 40\n1.8 100"},
		{"from one field into the next", sgPDF, ShapePart, []any{3, "⟦18G  75⟧%"}, "32G 0\n32G 1\n18G 75\n615M 40\n0 100"},
		{"last octet with mask", ip, ShapePart, []any{4, "10.0.0.⟦5⟧/24 brd"}, "1\n5\n137"},
		{"last octets of two rows", ip, ShapeColumn, []any{4, "10.0.0.⟦5⟧/24 brd", 5, "10.0.12.⟦137⟧/24 brd"}, "5\n137"},
		{"third octet", ip, ShapePart, []any{5, "10.0.⟦12⟧.137/24"}, "0\n0\n12"},
		{"first three octets", ip, ShapePart, []any{5, "⟦10.0.12⟧.137/24"}, "127.0.0\n10.0.0\n10.0.12"},
		{"pid in brackets", logs, ShapePart, []any{0, "sshd[⟦2211⟧]"}, "2211\n1\n120455"},
		{"pids of two rows", logs, ShapeColumn, []any{0, "sshd[⟦2211⟧]", 3, "sshd[⟦120455⟧]"}, "2211\n120455"},
		{"name and pid", logs, ShapeAreas, []any{0, "⟦sshd⟧[", 0, "[⟦2211⟧]"}, "sshd 2211\nsystemd 1\nsshd 120455"},
		{"name in parentheses", logs, ShapePart, []any{1, "(⟦java⟧)"}, "java"},
		{"file without extension", ls, ShapePart, []any{1, "⟦app-1.2.3⟧.tar.gz"}, "app-1.2.3\nkernel-5.14.0\nnotes.old"},
		{"version of two files", ls, ShapeColumn, []any{1, "app-⟦1.2.3⟧.tar.gz", 2, "kernel-⟦5.14.0⟧.rpm"}, "1.2.3\n5.14.0"},
		{"quoted value of a key", blkid, ShapePart, []any{0, " UUID=\"⟦aaaa-1111⟧\""}, "aaaa-1111\nBb2x-9\n2024-05"},
		{"quoted value with spaces", blkid, ShapePart, []any{2, "LABEL=\"⟦RHEL 8 DVD⟧\""}, "RHEL 8 DVD"},
		{"value of a key that moves", kv, ShapePart, []any{0, "host=⟦web01⟧"}, "web01\ndb01\ndb02"},
		{"value of a key that moves, two rows", kv, ShapeColumn, []any{1, "host=⟦db01⟧", 2, "host=⟦db02⟧"}, "db01\ndb02"},
		{"number of a key", kv, ShapePart, []any{0, "used=⟦75⟧%"}, "75\n9\n100"},
		{"key after a comma", kv, ShapePart, []any{0, ",tx=⟦88⟧"}, "88\n1024\n6"},
		{"two keys", kv, ShapeAreas, []any{0, "host=⟦web01⟧", 0, "used=⟦75⟧%"}, "web01 75\ndb01 9\ndb02 100"},
		{"unit only", sgPDF, ShapePart, []any{3, " 70⟦G⟧ "}, "G\nG\nG\nM\nT"},
		{"name after tree lines", tree, ShapePart, []any{3, "└─⟦sda2⟧"}, "NAME\nsda\nsda1\nsda2\nrhel-root"},
		{"tree name and size", tree, ShapeAreas, []any{3, "└─⟦sda2⟧", 3, " ⟦99⟧G"}, "sda 100\nsda1 1\nsda2 99\nrhel-root 70"},
		{"option without dashes", "a --max-size 10\nb --port 20\n", ShapePart, []any{0, "--⟦max-size⟧"}, "max-size\nport"},
		{"csv, two columns", csv, ShapeAreas, []any{1, "⟦web01⟧,", 1, ",⟦up⟧"}, "name state\nweb01 up\ndb01 down\ndb02 up"},
		{"csv, name and number", csv, ShapeAreas, []any{1, "⟦web01⟧,", 1, ",⟦75⟧%"}, "web01 75\ndb01 8\ndb02 100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := sgTCap(tc.raw)
			s := sgPSel(t, c, tc.shape, tc.sel...)
			cs := sgTSuggest(c, s)
			if len(cs) == 0 {
				t.Fatal("no candidate")
			}
			if cs[0].Output != tc.first || cs[0].Similar {
				t.Errorf("first candidate gives %q, want %q:%s", cs[0].Output, tc.first, sgTDump(cs))
			}
			exact := false
			for _, x := range cs {
				exact = exact || x.Exact
			}
			if !exact {
				t.Errorf("no candidate prints only the selection:%s", sgTDump(cs))
			}
			sgPCheck(t, c, cs)
		})
	}
}

// Nothing prints exactly the selection: close commands, and every one has the mark.
func TestSuggestSimilar(t *testing.T) {
	c := sgTCap(sgPDF)
	for _, tc := range []struct {
		name string
		sel  Selection
		want string
	}{
		{"block over a part of the header", sgPSel(t, c, ShapeColumn, 0, "U⟦se%⟧", 1, " ⟦0%⟧", 2, " ⟦1%⟧", 3, " ⟦75%⟧", 4, " ⟦40%⟧", 5, " ⟦100%⟧"),
			"0%\n1%\n75%\n40%\n100%"},
		{"block cuts a wide value", sgPSel(t, c, ShapeColumn, 3, "⟦70G⟧", 4, "10⟦14M⟧", 5, "⟦1.8T⟧  1"), "70G\n1014M\n1.8T"},
		{"parts that a command cannot join", sgPSel(t, c, ShapeAreas, 4, "⟦10⟧14M  4", 4, " 101⟦4⟧M  4"), "1014M"},
	} {
		cs := sgTSuggest(c, tc.sel)
		found := false
		for _, x := range cs {
			if !x.Similar || !strings.HasPrefix(x.Label, "비슷함") {
				t.Errorf("%s: no mark: %+v", tc.name, x)
			}
			found = found || x.Output == tc.want
		}
		if !found {
			t.Errorf("%s: want %q:%s", tc.name, tc.want, sgTDump(cs))
		}
		sgPCheck(t, c, cs)
	}
	c.Raw = []byte("other output\n")
	if cs := sgTSuggest(c, sgPSel(t, c, ShapeColumn, 0, "U⟦se%⟧", 1, " ⟦0%⟧")); len(cs) != 0 {
		t.Errorf("candidates for a wrong capture:%s", sgTDump(cs))
	}
}

// Lines of another form must not add wrong text, whatever the candidate.
func TestSuggestPartNoJunk(t *testing.T) {
	c := sgTCap("Dec 22 node01 sshd[2211]: login\nDec 22 node01 kernel: x\nDec 22 node01 crond[9]: run\n")
	for _, x := range sgTSuggest(c, sgPSel(t, c, ShapePart, 0, "sshd[⟦2211⟧]")) {
		if strings.Contains(x.Output, "k") || strings.Contains(x.Output, "[") {
			t.Errorf("%s gives %q", x.Filter, x.Output)
		}
	}
}
