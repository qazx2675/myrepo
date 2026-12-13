package main

import (
	"reflect"
	"testing"
)

func feedAll(chunks ...string) ([]Event, *inputParser) {
	var p inputParser
	var out []Event
	for _, c := range chunks {
		out = append(out, p.Feed([]byte(c))...)
	}
	return out, &p
}

func kinds(evs []Event) []evKind {
	var k []evKind
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return k
}

func TestParseKeys(t *testing.T) {
	cases := []struct {
		in   string
		want []evKind
	}{
		{"\x1b[A\x1b[B\x1b[C\x1b[D", []evKind{evUp, evDown, evRight, evLeft}},
		{"\x1bOA\x1bOB\x1bOH\x1bOF", []evKind{evUp, evDown, evHome, evEnd}},
		{"\x1b[5~\x1b[6~\x1b[1~\x1b[4~\x1b[7~\x1b[8~\x1b[H\x1b[F", []evKind{evPgUp, evPgDn, evHome, evEnd, evHome, evEnd, evHome, evEnd}},
		{"\r\n\t\x7f\x08\x03", []evKind{evEnter, evEnter, evTab, evBackspace, evBackspace, evCtrlC}},
		{"\x1b[Z", []evKind{evTab}},
		{"\x1b[1;5A", []evKind{evUp}},
		{"\x1b[3~", nil},                       // Delete: ignored
		{"\x01\x1a", []evKind{evCtrl, evCtrl}}, // Ctrl+A, Ctrl+Z
		{"\x1c\x1f", nil},                      // other control bytes: ignored
		{"\x1bx", []evKind{evEsc, evRune}},     // ESC + other byte: Esc, then the byte
		{"\x1b\x1b[A", []evKind{evEsc, evUp}},
	}
	for _, c := range cases {
		got, p := feedAll(c.in)
		if !reflect.DeepEqual(kinds(got), c.want) {
			t.Errorf("%q: got %v want %v", c.in, kinds(got), c.want)
		}
		if p.Pending() {
			t.Errorf("%q: unexpected pending bytes", c.in)
		}
	}
}

func TestParseRunesAndHangul(t *testing.T) {
	got, _ := feedAll("aZ/가힣")
	want := []rune{'a', 'Z', '/', '가', '힣'}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, r := range want {
		if got[i].Kind != evRune || got[i].R != r {
			t.Errorf("%d: got %+v want %q", i, got[i], r)
		}
	}
}

func TestParseHangulSplitAcrossReads(t *testing.T) {
	b := []byte("한")
	for i := 1; i < len(b); i++ {
		var p inputParser
		if evs := p.Feed(b[:i]); len(evs) != 0 {
			t.Fatalf("split %d: early events %v", i, evs)
		}
		if !p.Pending() || p.PendingLoneEsc() {
			t.Fatalf("split %d: partial rune must stay pending (not as lone ESC)", i)
		}
		evs := p.Feed(b[i:])
		if len(evs) != 1 || evs[0].R != '한' {
			t.Fatalf("split %d: got %v", i, evs)
		}
	}
}

func TestParseMouseSGR(t *testing.T) {
	got, _ := feedAll("\x1b[<0;10;5M\x1b[<0;10;5m\x1b[<64;3;4M\x1b[<65;3;4M\x1b[<4;1;1M\x1b[<2;7;8M")
	want := []MouseEvt{
		{Btn: 0, X: 9, Y: 4, Press: true},
		{Btn: 0, X: 9, Y: 4, Press: false},
		{Btn: btnWheelUp, X: 2, Y: 3, Press: true},
		{Btn: btnWheelDown, X: 2, Y: 3, Press: true},
		{Btn: 0, X: 0, Y: 0, Press: true}, // shift bit removed
		{Btn: 2, X: 6, Y: 7, Press: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	for i := range want {
		if got[i].Kind != evMouse || got[i].Mouse != want[i] {
			t.Errorf("%d: got %+v want %+v", i, got[i].Mouse, want[i])
		}
	}
}

func TestParseMouseBad(t *testing.T) {
	for _, s := range []string{"\x1b[<0;10M", "\x1b[<0;0;5M", "\x1b[<0:1;1M", "\x1b[<0;1;1;1M", "\x1b[<0;1;1X"} {
		got, p := feedAll(s)
		if len(got) != 0 || p.Pending() {
			t.Errorf("%q: got %v pending=%v", s, got, p.Pending())
		}
	}
}

// Every split of a mixed stream into two reads (and byte by byte) gives the same events.
func TestParseSplitAtEveryBoundary(t *testing.T) {
	stream := "j\x1b[A\x1b[<0;12;3M\x1b[<0;12;3m가\x1bOB\x1b[6~\r/나x\x1b[<64;1;1M\t"
	whole, p := feedAll(stream)
	if p.Pending() {
		t.Fatal("whole stream left pending bytes")
	}
	if len(whole) != 13 {
		t.Fatalf("whole: %d events %v", len(whole), whole)
	}
	for i := 1; i < len(stream); i++ {
		got, p := feedAll(stream[:i], stream[i:])
		if !reflect.DeepEqual(got, whole) || p.Pending() {
			t.Fatalf("split at %d: got %v want %v", i, got, whole)
		}
	}
	var bytesOne []string
	for i := 0; i < len(stream); i++ {
		bytesOne = append(bytesOne, stream[i:i+1])
	}
	got, _ := feedAll(bytesOne...)
	if !reflect.DeepEqual(got, whole) {
		t.Fatalf("byte by byte: got %v", got)
	}
}

func TestParseEscSplitFromArrow(t *testing.T) {
	var p inputParser
	if evs := p.Feed([]byte{0x1b}); len(evs) != 0 {
		t.Fatalf("lone ESC gave %v", evs)
	}
	if !p.PendingLoneEsc() {
		t.Fatal("lone ESC must be pending")
	}
	evs := p.Feed([]byte("[B"))
	if !reflect.DeepEqual(kinds(evs), []evKind{evDown}) {
		t.Fatalf("ESC + [B: got %v", kinds(evs))
	}
	// ESC [ split from the final byte: no timer, it waits for the rest
	if evs := p.Feed([]byte("\x1b[")); len(evs) != 0 || p.PendingLoneEsc() || !p.Pending() {
		t.Fatalf("ESC[ : %v lone=%v", evs, p.PendingLoneEsc())
	}
	if evs := p.Feed([]byte("A")); !reflect.DeepEqual(kinds(evs), []evKind{evUp}) {
		t.Fatalf("got %v", kinds(evs))
	}
}

func TestParseLoneEscFlush(t *testing.T) {
	var p inputParser
	p.Feed([]byte("j\x1b"))
	if !p.PendingLoneEsc() {
		t.Fatal("ESC at the end of a read must wait")
	}
	evs := p.FlushEsc()
	if !reflect.DeepEqual(kinds(evs), []evKind{evEsc}) {
		t.Fatalf("flush: %v", kinds(evs))
	}
	if p.Pending() || p.FlushEsc() != nil {
		t.Fatal("flush must empty the parser once")
	}
}

func TestParseGarbageDoesNotWedge(t *testing.T) {
	var p inputParser
	long := "\x1b["
	for i := 0; i < 100; i++ {
		long += "1"
	}
	p.Feed([]byte(long))
	evs := p.Feed([]byte("A"))
	_ = evs
	if len(p.pend) > maxPending {
		t.Fatalf("pending grew to %d", len(p.pend))
	}
	evs = p.Feed([]byte("\x1b[B"))
	found := false
	for _, e := range evs {
		if e.Kind == evDown {
			found = true
		}
	}
	if !found {
		t.Fatalf("parser wedged: %v", evs)
	}
}

func TestParseFnKeys(t *testing.T) {
	cases := map[string]int{
		"\x1bOQ": 2, "\x1bOR": 3, "\x1bOS": 4,
		"\x1b[12~": 2, "\x1b[13~": 3, "\x1b[14~": 4, "\x1b[15~": 5,
		"\x1b[17~": 6, "\x1b[18~": 7, "\x1b[19~": 8, "\x1b[20~": 9,
	}
	for in, n := range cases {
		evs, _ := feedAll(in)
		if len(evs) != 1 || evs[0].Kind != evFn || evs[0].N != n {
			t.Errorf("%q: got %+v, want F%d", in, evs, n)
		}
	}
	// F1 and Shift+F2 are not toggle keys: consumed, no event
	for _, in := range []string{"\x1bOP", "\x1b[1;2Q", "\x1b[11~", "\x1b[21~"} {
		if evs, p := feedAll(in); len(evs) != 0 || p.Pending() {
			t.Errorf("%q: got %+v pending=%v, want nothing", in, evs, p.Pending())
		}
	}
}

func TestParseCtrlKeys(t *testing.T) {
	cases := []struct {
		in   string
		kind evKind
		r    rune
	}{
		{"\x00", evCtrl, ' '}, {"\x07", evCtrl, 'g'}, {"\x1a", evCtrl, 'z'}, {"\x13", evCtrl, 's'},
		{"\x03", evCtrlC, 0}, {"\x08", evBackspace, 0}, {"\t", evTab, 0}, {"\r", evEnter, 0}, {"\n", evEnter, 0},
	}
	for _, c := range cases {
		evs, _ := feedAll(c.in)
		if len(evs) != 1 || evs[0].Kind != c.kind || evs[0].R != c.r {
			t.Errorf("%q: got %+v, want kind %d r %q", c.in, evs, c.kind, c.r)
		}
	}
}

func TestFnSplitRead(t *testing.T) {
	evs, p := feedAll("\x1bO", "Q")
	if len(evs) != 1 || evs[0].Kind != evFn || evs[0].N != 2 || p.Pending() {
		t.Fatalf("got %+v pending=%v, want one F2", evs, p.Pending())
	}
	evs, _ = feedAll("\x1b[1", "5~")
	if len(evs) != 1 || evs[0].Kind != evFn || evs[0].N != 5 {
		t.Fatalf("got %+v, want one F5", evs)
	}
}
