package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

var sgTColor = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// sgTCap builds a Capture by hand: Lines = Raw without colour codes.
func sgTCap(raw string) Capture {
	ls := strings.Split(sgTColor.ReplaceAllString(raw, ""), "\n")
	if ls[len(ls)-1] == "" {
		ls = ls[:len(ls)-1]
	}
	return Capture{Raw: []byte(raw), Lines: ls}
}

// sgTArea finds sub in a line, after byte offset from.
func sgTArea(t *testing.T, c Capture, line int, sub string, from int) Area {
	t.Helper()
	i := strings.Index(c.Lines[line][from:], sub)
	if i < 0 {
		t.Fatalf("%q not in line %d: %q", sub, line, c.Lines[line])
	}
	return Area{line, from + i, from + i + len(sub)}
}

func sgTPart(t *testing.T, c Capture, line int, sub string) Selection {
	return Selection{Shape: ShapePart, Areas: []Area{sgTArea(t, c, line, sub, 0)}}
}

func sgTSuggest(c Capture, s Selection) []Candidate {
	return Suggest(context.Background(), c, s)
}

func sgTFind(cs []Candidate, filter string) *Candidate {
	for i := range cs {
		if cs[i].Filter == filter {
			return &cs[i]
		}
	}
	return nil
}

func sgTDump(cs []Candidate) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString("\n  " + c.Label + " | " + c.Filter + " | " + strings.ReplaceAll(c.Output, "\n", "/"))
	}
	return b.String()
}

// sgTExact returns the first exact candidate that is not fixed (or fixed when fixed is true).
func sgTExact(cs []Candidate, fixed bool) *Candidate {
	for i := range cs {
		if cs[i].Exact && cs[i].Fixed == fixed {
			return &cs[i]
		}
	}
	return nil
}

func sgTNoBang(t *testing.T, cs []Candidate) {
	t.Helper()
	if len(cs) > sugMax {
		t.Errorf("more than %d candidates: %d", sugMax, len(cs))
	}
	for _, c := range cs {
		if strings.Contains(c.Filter, "!") {
			t.Errorf("filter has '!': %s", c.Filter)
		}
	}
}

const sgTDF = `Filesystem  Size  Used Avail Use% Mounted on
/dev/sda1    50G   20G   30G  40% /
/dev/sdb1   100G   90G   10G  90% /data
`

// S1: df -h, 40%
func TestSuggestS1(t *testing.T) {
	c := sgTCap(sgTDF)
	cs := sgTSuggest(c, sgTPart(t, c, 1, "40%"))
	want := []struct {
		filter, out  string
		exact, fixed bool
	}{
		{`awk '{print $5}'`, "Use%\n40%\n90%", false, false},
		{`awk 'NR>1{print $5}'`, "40%\n90%", false, false},
		{`awk '$1=="/dev/sda1"{print $5}'`, "40%", true, false},
		{`awk 'NR==2{print $5}'`, "40%", true, true},
	}
	if len(cs) != len(want) {
		t.Fatalf("got %d candidates:%s", len(cs), sgTDump(cs))
	}
	for i, w := range want {
		g := cs[i]
		if g.Filter != w.filter || g.Output != w.out || g.Exact != w.exact || g.Fixed != w.fixed {
			t.Errorf("candidate %d: got %+v want %+v", i, g, w)
		}
	}
	sgTNoBang(t, cs)
}

// S1 with the real df of the lab (long device name, many tmpfs lines)
func TestSuggestS1Real(t *testing.T) {
	c := sgTCap(`Filesystem           Size  Used Avail Use% Mounted on
devtmpfs             4.7G     0  4.7G   0% /dev
tmpfs                4.7G   84K  4.7G   1% /dev/shm
tmpfs                4.7G  485M  4.2G  11% /run
tmpfs                4.7G     0  4.7G   0% /sys/fs/cgroup
/dev/mapper/rl-root   62G   55G  6.3G  90% /
/dev/sda1           1014M  400M  615M  40% /boot
`)
	cs := sgTSuggest(c, sgTPart(t, c, 5, "90%"))
	e := sgTExact(cs, false)
	if e == nil || e.Output != "90%" || !strings.Contains(e.Filter, "/dev/mapper/rl-root") {
		t.Fatalf("no exact value candidate:%s", sgTDump(cs))
	}
	// the tmpfs line: its first word is not unique, so another key must be found
	cs = sgTSuggest(c, sgTPart(t, c, 3, "11%"))
	if e := sgTExact(cs, false); e == nil || e.Output != "11%" {
		t.Fatalf("tmpfs: no exact value candidate:%s", sgTDump(cs))
	}
}

// S2: ip a, an address without /24
func TestSuggestS2(t *testing.T) {
	c := sgTCap(`1: lo: <LOOPBACK,UP,LOWER_UP> mtu 65536 qdisc noqueue state UNKNOWN group default qlen 1000
    link/loopback 00:00:00:00:00:00 brd 00:00:00:00:00:00
    inet 127.0.0.1/8 scope host lo
       valid_lft forever preferred_lft forever
2: ens160: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 qdisc mq state UP group default qlen 1000
    link/ether 00:0c:29:3f:8a:c1 brd ff:ff:ff:ff:ff:ff
    inet 10.0.0.5/24 brd 10.0.0.255 scope global noprefixroute ens160
       valid_lft forever preferred_lft forever
    inet6 fe80::20c:29ff:fe3f:8ac1/64 scope link noprefixroute
       valid_lft forever preferred_lft forever
`)
	cs := sgTSuggest(c, sgTPart(t, c, 6, "10.0.0.5"))
	if len(cs) == 0 {
		t.Fatal("no candidate")
	}
	for _, x := range cs {
		if !strings.Contains(x.Output, "10.0.0.5") {
			t.Errorf("output without the address: %s", x.Filter)
		}
	}
	e := sgTExact(cs, false)
	if e == nil || e.Output != "10.0.0.5" {
		t.Fatalf("no exact candidate without /24:%s", sgTDump(cs))
	}
	if f := sgTExact(cs, true); f == nil || f.Output != "10.0.0.5" {
		t.Errorf("no exact fixed candidate:%s", sgTDump(cs))
	}
	// the value-based candidate must come before the fixed one
	if len(cs) > 1 && cs[0].Fixed && !cs[len(cs)-1].Fixed {
		t.Errorf("fixed candidate first:%s", sgTDump(cs))
	}
	sgTNoBang(t, cs)
}

const sgTPasswd = `root:x:0:0:root:/root:/bin/bash
bin:x:1:1:bin:/bin:/sbin/nologin
daemon:x:2:2:daemon:/sbin:/sbin/nologin
adm:x:3:4:adm:/var/adm:/sbin/nologin
sshd:x:74:74:Privilege-separated SSH:/usr/share/empty.sshd:/sbin/nologin
`

// S3: /etc/passwd, a shell name
func TestSuggestS3(t *testing.T) {
	c := sgTCap(sgTPasswd)
	cs := sgTSuggest(c, Selection{Shape: ShapePart, Areas: []Area{sgTArea(t, c, 1, "/sbin/nologin", 0)}})
	var f *Candidate
	for i := range cs {
		if strings.Contains(cs[i].Filter, "-F:") && cs[i].Exact {
			f = &cs[i]
			break
		}
	}
	if f == nil || f.Output != "/sbin/nologin" {
		t.Fatalf("no -F: candidate:%s", sgTDump(cs))
	}
	if e := sgTFind(cs, `awk -F: '$1=="bin"{print $7}'`); e == nil {
		t.Errorf("no row-by-value candidate:%s", sgTDump(cs))
	}
	// a part of the shell path: "bash" of /bin/bash
	cs = sgTSuggest(c, sgTPart(t, c, 0, "bash"))
	if e := sgTExact(cs, false); e == nil && sgTExact(cs, true) == nil {
		t.Errorf("part of a piece: no exact candidate:%s", sgTDump(cs))
	}
}

const sgTPs = `UID          PID    PPID  C STIME TTY          TIME CMD
root           1       0  0 Dec12 ?        00:18:55 /usr/lib/systemd/systemd --switched-root --system --deserialize 18
root           2       0  0 Dec12 ?        00:00:00 [kthreadd]
root           3       2  0 Dec12 ?        00:00:00 [rcu_gp]
kim         4111    4100  0 10:02 pts/0    00:00:00 -bash
`

// S4: ps -ef, two separate columns
func TestSuggestS4(t *testing.T) {
	c := sgTCap(sgTPs)
	s := Selection{Shape: ShapeAreas, Areas: []Area{
		sgTArea(t, c, 2, "root", 0), sgTArea(t, c, 2, "2", 4)}}
	cs := sgTSuggest(c, s)
	if f := sgTFind(cs, `awk '{print $1,$2}'`); f == nil {
		t.Fatalf("no awk that prints both columns:%s", sgTDump(cs))
	}
	e := sgTExact(cs, false)
	if e == nil || e.Output != "root 2" || !strings.Contains(e.Filter, "$8==") {
		t.Errorf("no exact value candidate with [kthreadd] key:%s", sgTDump(cs))
	}
	if f := sgTFind(cs, `awk 'NR==3{print $1,$2}'`); f == nil || !f.Exact || !f.Fixed {
		t.Errorf("no exact fixed candidate:%s", sgTDump(cs))
	}
	// the same two columns on two lines
	s = Selection{Shape: ShapeAreas, Areas: []Area{
		sgTArea(t, c, 2, "root", 0), sgTArea(t, c, 2, "2", 4),
		sgTArea(t, c, 3, "root", 0), sgTArea(t, c, 3, "3", 4)}}
	cs = sgTSuggest(c, s)
	if f := sgTFind(cs, `awk 'NR>=3&&NR<=4{print $1,$2}'`); f == nil || f.Output != "root 2\nroot 3" || !f.Exact {
		t.Errorf("two lines:%s", sgTDump(cs))
	}
	// different columns on different lines (found by test/e2e.py)
	s = Selection{Shape: ShapeAreas, Areas: []Area{sgTArea(t, c, 2, "root", 0), sgTArea(t, c, 3, "3", 4)}}
	cs = sgTSuggest(c, s)
	if f := sgTFind(cs, `awk 'NR==3{print $1} NR==4{print $2}'`); f == nil || f.Output != "root\n3" || !f.Exact {
		t.Errorf("different columns:%s", sgTDump(cs))
	}
}

const sgTFree = `              total        used        free      shared  buff/cache   available
Mem:           9555        5001         431         530        4122        3718
Swap:          8059           5        8054
`

// S5: free -m, 2 lines x 2 columns
func TestSuggestS5(t *testing.T) {
	c := sgTCap(sgTFree)
	a1 := sgTArea(t, c, 1, "9555        5001", 0)
	a2 := sgTArea(t, c, 2, "8059           5", 0)
	cs := sgTSuggest(c, Selection{Shape: ShapeColumn, Areas: []Area{a1, a2}})
	if len(cs) == 0 {
		t.Fatal("no candidate")
	}
	for _, x := range cs {
		if !x.Exact || x.Output != "9555 5001\n8059 5" {
			t.Errorf("not only the block: %s -> %q", x.Filter, x.Output)
		}
	}
	if sgTFind(cs, `awk 'NR>=2&&NR<=3{print $2,$3}'`) == nil || sgTFind(cs, `awk '$1=="Mem:"||$1=="Swap:"{print $2,$3}'`) == nil {
		t.Errorf("missing candidates:%s", sgTDump(cs))
	}
}

// A drag over all rows of a column: the first candidate must not depend on the number of rows.
func TestSuggestWholeColumnDrag(t *testing.T) {
	c := sgTCap("Filesystem Use% Mounted\na1 10% /\na2 20% /b\na3 30% /c\na4 40% /d\na5 50% /e\na6 60% /f\n")
	var areas []Area
	for i, w := range []string{"10%", "20%", "30%", "40%", "50%", "60%"} {
		areas = append(areas, sgTArea(t, c, i+1, w, 0))
	}
	cs := sgTSuggest(c, Selection{Shape: ShapeColumn, Areas: areas})
	if len(cs) == 0 || cs[0].Filter != `awk 'NR>1{print $2}'` || !cs[0].Exact || cs[0].Fixed {
		t.Errorf("all rows:%s", sgTDump(cs))
	}
	cs = sgTSuggest(c, Selection{Shape: ShapeColumn, Areas: areas[:5]})
	if sgTFind(cs, `awk 'NR>1{print $2}'`) != nil {
		t.Errorf("a part of the rows must stay a block:%s", sgTDump(cs))
	}
}

// S6: tabs, Korean text, colour codes
func TestSuggestS6(t *testing.T) {
	tab := sgTCap("이름\t상태\t개수\n김철수\t정상\t3\n영희\t점검 중\t5\n")
	cs := sgTSuggest(tab, sgTPart(t, tab, 2, "점검 중"))
	if e := sgTExact(cs, false); e == nil || e.Output != "점검 중" {
		t.Errorf("tab + space field:%s", sgTDump(cs))
	}
	if sgTFind(cs, `awk -F'\t' '{print $2}'`) == nil {
		t.Errorf("no tab separator candidate:%s", sgTDump(cs))
	}
	// a part of a Korean word
	cs = sgTSuggest(tab, sgTPart(t, tab, 1, "철수"))
	if e := sgTExact(cs, true); e == nil || e.Output != "철수" {
		t.Errorf("part of Korean word:%s", sgTDump(cs))
	}
	// a whole Korean field
	cs = sgTSuggest(tab, sgTPart(t, tab, 1, "정상"))
	if e := sgTExact(cs, false); e == nil || e.Output != "정상" {
		t.Errorf("Korean field:%s", sgTDump(cs))
	}
	// colour codes in the captured bytes
	col := sgTCap("\x1b[1mNAME\x1b[0m   STATE\n\x1b[32mweb01\x1b[0m   \x1b[31mdown\x1b[0m\ndb01    up\n")
	cs = sgTSuggest(col, sgTPart(t, col, 1, "down"))
	e := sgTExact(cs, false)
	if e == nil || e.Output != "down" || !strings.HasPrefix(e.Filter, "sed ") {
		t.Errorf("colour codes:%s", sgTDump(cs))
	}
}

// S7: empty selections give nothing
func TestSuggestS7(t *testing.T) {
	c := sgTCap(sgTDF)
	for _, s := range []Selection{
		{},
		{Shape: ShapePart, Areas: []Area{{1, 10, 10}}},
		{Shape: ShapePart, Areas: []Area{{1, 9, 13}}}, // blanks only
		{Shape: ShapePart, Areas: []Area{{99, 0, 4}}},
		{Shape: ShapePart, Areas: []Area{{1, 40, 80}}}, // after the end of the line
	} {
		if cs := sgTSuggest(c, s); len(cs) != 0 {
			t.Errorf("selection %+v gave candidates:%s", s, sgTDump(cs))
		}
	}
}

// S8: special characters in the text and in the keys
func TestSuggestS8(t *testing.T) {
	rows := []string{`a'b`, `"q"`, `$HOME`, `back\s`, `star*`, `[br]`, `dot.x`, `sl/ash`, `bang!`, `pct%d&`}
	var b strings.Builder
	b.WriteString("name   value\n")
	for i, r := range rows {
		b.WriteString(r + "   x" + string(rune('a'+i)) + "\n")
	}
	c := sgTCap(b.String())
	for i, r := range rows {
		// select the value: the key is the special name
		cs := sgTSuggest(c, sgTPart(t, c, i+1, "x"+string(rune('a'+i))))
		sgTNoBang(t, cs)
		e := sgTExact(cs, false)
		if e == nil || e.Output != "x"+string(rune('a'+i)) {
			if strings.Contains(r, "!") {
				continue // the key candidate may not appear
			}
			t.Errorf("row %q: no exact value candidate:%s", r, sgTDump(cs))
		}
		if sgTExact(cs, true) == nil {
			t.Errorf("row %q: no exact fixed candidate:%s", r, sgTDump(cs))
		}
		// select the special name itself: the key is the value
		cs = sgTSuggest(c, sgTPart(t, c, i+1, r))
		sgTNoBang(t, cs)
		if e := sgTExact(cs, false); e == nil || e.Output != r {
			t.Errorf("name %q: no exact candidate:%s", r, sgTDump(cs))
		}
	}
	// a key with every special character at once
	c2 := sgTCap("k1   v1\n" + `q'"$\*[.x   v2` + "\nk3   v3\n")
	cs := sgTSuggest(c2, sgTPart(t, c2, 1, "v2"))
	e := sgTExact(cs, false)
	if e == nil || e.Output != "v2" || !strings.Contains(e.Filter, `q`) {
		t.Errorf("all specials:%s", sgTDump(cs))
	}
	// fallback grep with special text inside a field
	c3 := sgTCap("id=a'b$c\\d*[e\n")
	cs = sgTSuggest(c3, sgTPart(t, c3, 0, `a'b$c\d*[e`))
	if e := sgTExact(cs, false); e == nil || e.Output != `a'b$c\d*[e` {
		t.Errorf("piece with specials:%s", sgTDump(cs))
	}
	cs = sgTSuggest(c3, sgTPart(t, c3, 0, `b$c\d`))
	sgTNoBang(t, cs)
	if e := sgTExact(cs, true); e == nil || e.Output != `b$c\d` {
		t.Errorf("fallback with specials:%s", sgTDump(cs))
	}
}

const sgTNs = `;; Truncated, retrying in TCP mode.
Server:		10.0.0.1
Address:	10.0.0.1#53

Non-authoritative answer:
Name:	node01
Address: 10.0.0.11
`

// S9: nslookup, the address of the host and not the DNS server
func TestSuggestS9(t *testing.T) {
	c := sgTCap(sgTNs)
	cs := sgTSuggest(c, sgTPart(t, c, 6, "10.0.0.11"))
	if len(cs) == 0 {
		t.Fatal("no candidate")
	}
	want := `awk '/^Name:/{f=1} f&&/^Address/{print $2; exit}'`
	if cs[0].Filter != want || cs[0].Output != "10.0.0.11" || !cs[0].Exact || cs[0].Fixed {
		t.Fatalf("first candidate is wrong:%s", sgTDump(cs))
	}
	for _, x := range cs {
		if strings.Contains(x.Output, "#53") || strings.Contains(x.Output, ";;") || strings.Contains(x.Output, "10.0.0.1\n") {
			t.Errorf("DNS server in output: %s", x.Filter)
		}
	}
	// the same with two addresses: the first one
	c = sgTCap(sgTNs + "Address: 10.0.0.12\n")
	cs = sgTSuggest(c, sgTPart(t, c, 6, "10.0.0.11"))
	if len(cs) == 0 || cs[0].Filter != want || cs[0].Output != "10.0.0.11" {
		t.Errorf("two addresses:%s", sgTDump(cs))
	}
	// another layout: "Address 1:" lines of other nslookup programs
	c = sgTCap("Server:    10.0.0.1\nAddress 1: 10.0.0.1 dns.local\n\nName:      node02\nAddress 1: 10.0.0.22 node02.local\n")
	cs = sgTSuggest(c, sgTPart(t, c, 4, "10.0.0.22"))
	if len(cs) == 0 || cs[0].Output != "10.0.0.22" || !strings.Contains(cs[0].Filter, "/^Name:/") {
		t.Errorf("Address 1 layout:%s", sgTDump(cs))
	}
}

// full lines
func TestSuggestLines(t *testing.T) {
	c := sgTCap(sgTDF)
	s := Selection{Shape: ShapeLines, Areas: []Area{{1, 0, len(c.Lines[1])}, {2, 0, len(c.Lines[2])}}}
	cs := sgTSuggest(c, s)
	if f := sgTFind(cs, `sed -n '2,3p'`); f == nil || !f.Exact || !f.Fixed {
		t.Errorf("sed range:%s", sgTDump(cs))
	}
	if g := sgTFind(cs, `grep -F -e '/dev/sda1    50G   20G   30G  40% /' -e '/dev/sdb1   100G   90G   10G  90% /data'`); g == nil || !g.Exact || g.Fixed {
		t.Errorf("grep:%s", sgTDump(cs))
	}
	// one line: a word that only this line has
	s = Selection{Shape: ShapeLines, Areas: []Area{{2, 0, len(c.Lines[2])}}}
	cs = sgTSuggest(c, s)
	e := sgTExact(cs, false)
	if e == nil || !strings.HasPrefix(e.Filter, "grep -F -e '") || e.Output != strings.TrimSpace(c.Lines[2]) {
		t.Errorf("one line:%s", sgTDump(cs))
	}
	// lines that are not next to each other
	s = Selection{Shape: ShapeLines, Areas: []Area{{0, 0, len(c.Lines[0])}, {2, 0, len(c.Lines[2])}}}
	cs = sgTSuggest(c, s)
	if f := sgTFind(cs, `sed -n '1p;3p'`); f == nil || !f.Exact {
		t.Errorf("split lines:%s", sgTDump(cs))
	}
}

// a part that no field rule covers uses the character position or the text
func TestSuggestFallback(t *testing.T) {
	c := sgTCap("alpha   beta99gamma   x\ndelta   beta77omega   y\n")
	cs := sgTSuggest(c, sgTPart(t, c, 0, "a99g"))
	if e := sgTExact(cs, true); e == nil || e.Output != "a99g" {
		t.Errorf("no exact fixed candidate:%s", sgTDump(cs))
	}
	if g := sgTFind(cs, `grep -oF -e 'a99g'`); g == nil || !g.Exact || g.Fixed {
		t.Errorf("no grep candidate:%s", sgTDump(cs))
	}
}

// a filter that does not print the selection is never returned
func TestSuggestNoWrongCommand(t *testing.T) {
	c := sgTCap(sgTDF)
	s := sgTPart(t, c, 1, "40%")
	// the capture changes between the screen and the raw bytes: the candidates must fail
	c.Raw = []byte("other output\n")
	if cs := sgTSuggest(c, s); len(cs) != 0 {
		t.Errorf("candidates for a wrong capture:%s", sgTDump(cs))
	}
}
