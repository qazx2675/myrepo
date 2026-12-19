package shell

import (
	"strings"
	"testing"
)

func TestCutInitEcho(t *testing.T) {
	cmd := `source $GOSH_INIT`
	cases := []struct{ in, want string }{
		{cmd + "\r\nwelcome\r\nvm:/tmp# " + cmd + "\r\n", "welcome\r\n"},
		{"welcome\r\nvm:/tmp# " + cmd + "\r\n", "welcome\r\n"},
		{"vm:/tmp# sour", ""},
		{"motd\r\nvm# source $GOS\r\nH_INIT\r\n", "motd\r\n"},
		{cmd + "\r\nvm# ", ""},
	}
	for _, c := range cases {
		if got := string(cutInitEcho([]byte(c.in), cmd)); got != c.want {
			t.Errorf("%q → %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLineBuf(t *testing.T) {
	var b lineBuf
	b.insert("echo hello world")
	b.killWordBack()
	if b.String() != "echo hello " {
		t.Fatalf("killWordBack %q", b.String())
	}
	b.yank()
	if b.String() != "echo hello world" {
		t.Fatalf("yank %q", b.String())
	}
	b.home()
	b.wordRight()
	if b.cur != 4 {
		t.Fatalf("wordRight %d", b.cur)
	}
	b.killToEnd()
	if b.String() != "echo" {
		t.Fatalf("killToEnd %q", b.String())
	}
	b.set("ls a; cd /tm")
	w, start, idx := b.currentWord()
	if w != "/tm" || idx != 1 || start != 9 {
		t.Fatalf("currentWord %q %d %d", w, start, idx)
	}
	if ghostWord(" foo bar") != " foo" || lastArg("cp a b") != "b" {
		t.Fatal("ghostWord/lastArg")
	}
}

func TestKeyParser(t *testing.T) {
	var p keyParser
	ks := p.feed([]byte("a\x1b[A\x1bOQ\x1b[20~\x00\x1b[1;5C한\r\x1b"))
	kinds := []keyKind{kRune, kUp, kFn, kFn, kCtrlSpace, kCtrlRight, kRune, kEnter, kEsc}
	if len(ks) != len(kinds) {
		t.Fatalf("got %d keys: %+v", len(ks), ks)
	}
	for i, k := range ks {
		if k.kind != kinds[i] {
			t.Errorf("%d: kind %d want %d", i, k.kind, kinds[i])
		}
	}
	if ks[2].n != 2 || ks[3].n != 9 || ks[6].r != '한' {
		t.Errorf("fn/rune values: %+v", ks)
	}
	// 붙여넣기가 청크 사이에 걸쳐도
	ks = p.feed([]byte("\x1b[200~line1\nli"))
	if len(ks) != 0 {
		t.Fatalf("paste early: %+v", ks)
	}
	ks = p.feed([]byte("ne2\x1b[20"))
	ks = append(ks, p.feed([]byte("1~x"))...)
	if len(ks) != 2 || ks[0].kind != kPaste || ks[0].text != "line1\nline2" || ks[1].r != 'x' {
		t.Fatalf("paste: %+v", ks)
	}
	// UTF-8 이 잘려도
	b := []byte("가")
	ks = p.feed(b[:1])
	ks = append(ks, p.feed(b[1:])...)
	if len(ks) != 1 || ks[0].r != '가' {
		t.Fatalf("split utf8 %+v", ks)
	}
}

type recHandler struct {
	text    strings.Builder
	markers []string
	csi     []string
}

func (h *recHandler) onSeg(b []byte, k segKind) {
	if k == segText {
		h.text.Write(b)
	}
}
func (h *recHandler) onMarker(p string) { h.markers = append(h.markers, p) }
func (h *recHandler) onCSI(seq []byte, params string, priv byte, final byte) []byte {
	h.csi = append(h.csi, string(seq))
	return nil
}
func (h *recHandler) onRIS() {}

func TestVTParser(t *testing.T) {
	var v vtParser
	h := &recHandler{}
	in := "a\x1b]7766;A\x07vm# \x1b]7766;B\x07b\x1b[?1049hc\x1b]0;title\x07d\x1b]7766;P;/usr/bin\x1b\\"
	// 한 바이트씩 넣어도 같은 결과
	for i := 0; i < len(in); i++ {
		v.feed([]byte{in[i]}, h)
	}
	if h.text.String() != "avm# bcd" {
		t.Errorf("text %q", h.text.String())
	}
	if strings.Join(h.markers, ",") != "A,B,P;/usr/bin" {
		t.Errorf("markers %v", h.markers)
	}
	if len(h.csi) != 1 || h.csi[0] != "\x1b[?1049h" {
		t.Errorf("csi %v", h.csi)
	}
}

func TestLineStylesBash(t *testing.T) {
	s := &Session{aliases: map[string]bool{}, cmds: newCmdCache(), shellPATH: "/usr/bin:/bin"}
	line := `echo $(hostname) 2>&1; for i in 1; do echo x; done`
	st := s.lineStyles(line)
	rs := []rune(line)
	for i, r := range rs {
		if st[i] == "\x1b[31m" {
			t.Errorf("빨강으로 칠해진 글자 %d %q (%q)", i, r, string(rs[i:]))
			break
		}
	}
	st = s.lineStyles("nosuchcmd-xyz arg")
	if st[0] != "\x1b[31m" {
		t.Errorf("없는 명령이 빨강이 아님: %q", st[0])
	}
}
