package koterm

import (
	"strings"
	"testing"
)

func TestTable(t *testing.T) {
	for s, want := range map[rune]uint16{'가': 0xb0a1, '힣': 0xc652, '한': 0xc7d1, '뷁': 0x94ee, '漢': 0xf9d3, '똠': 0x8c63} {
		c, ok := ToCP949(s)
		if !ok || c != want {
			t.Errorf("%c = %#x %v, 기대 %#x", s, c, ok, want)
		}
		if r, ok := fromCP949(want); !ok || r != s {
			t.Errorf("%#x → %c", want, r)
		}
	}
	for r := rune(0xac00); r <= 0xd7a3; r++ { // 한글 11172자가 모두 있고 되돌아온다
		c, ok := ToCP949(r)
		if x, ok2 := fromCP949(c); !ok || !ok2 || x != r || Roman(r) == "" {
			t.Fatalf("%c", r)
		}
	}
}

// 한 바이트씩 나뉘어 와도 같고, 색 코드와 폭이 그대로다.
func TestEUCKR(t *testing.T) {
	in := "\x1b[1;32m[정상]\x1b[0m  svr001 │ 기준값 → 80…\r\n"
	want := "\x1b[1;32m[\xc1\xa4\xbb\xf3]\x1b[0m  svr001 | \xb1\xe2\xc1\xd8\xb0\xaa > 80~\r\n"
	a := &Encoder{Mode: EUCKR}
	if g := string(a.Encode([]byte(in))); g != want {
		t.Errorf("%q\n기대 %q", g, want)
	}
	b, g := &Encoder{Mode: EUCKR}, ""
	for i := range []byte(in) {
		g += string(b.Encode([]byte(in)[i : i+1]))
	}
	if g != want {
		t.Errorf("나뉜 입력 %q", g)
	}
	d := &Decoder{}
	if g := string(d.Decode([]byte("\xb0"))) + string(d.Decode([]byte("\xa1a\x1b[A"))); g != "가a\x1b[A" {
		t.Errorf("입력 %q", g)
	}
}

// 글꼴 없는 콘솔: ASCII 만 나가고, 늘어난 만큼 빈칸을 줄이고, 창을 넘지 않는다.
func TestASCII(t *testing.T) {
	e := &Encoder{Mode: ASCII, Width: func() int { return 40 }}
	g := string(e.Encode([]byte("결과         호스트     비고\n[OK]         svr001     정상\n" + strings.Repeat("가", 60) + "\nx\n")))
	for _, c := range []byte(g) {
		if c >= 0x80 {
			t.Fatalf("ASCII 가 아님 %q", g)
		}
	}
	ls := strings.Split(g, "\n")
	if strings.Index(ls[0], "hoseuteu") != strings.Index(ls[1], "svr001") || strings.Index(ls[0], "bigo") != strings.Index(ls[1], "jeongsang") {
		t.Errorf("열이 어긋남\n%s", g)
	}
	if len(ls[2]) != 40 || ls[3] != "x" {
		t.Errorf("창 폭 %d %q", len(ls[2]), ls[3])
	}
}
