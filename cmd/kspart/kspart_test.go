package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"gosh/internal/kspart"
	"gosh/internal/width"
)

// decodeAll 은 조각으로 나눠 오는 입력을 실제 루프처럼 읽는다. 마지막에는 시간 초과로 비운다.
func decodeAll(chunks ...string) []key {
	var buf []byte
	var out []key
	drain := func(final bool) {
		for len(buf) > 0 {
			k, n := decode(buf, final)
			if n == 0 {
				return
			}
			buf = buf[n:]
			if k.kind != kNone {
				out = append(out, k)
			}
		}
	}
	for _, c := range chunks {
		buf = append(buf, c...)
		drain(false)
	}
	drain(true)
	return out
}

func TestDecode(t *testing.T) {
	r := func(c rune) key { return key{kind: kRune, r: c} }
	k := func(c keyKind) key { return key{kind: c} }
	p := func(s string) key { return key{kind: kPaste, text: s} }
	han := "한"
	for _, c := range []struct {
		name string
		in   []string
		want []key
	}{
		{"글자와 한글", []string{"a" + han[:1], han[1:]}, []key{r('a'), r('한')}},
		{"Enter", []string{"\r", "\r\n", "\n"}, []key{k(kEnter), k(kEnter), k(kEnter)}},
		{"ESC 홀로", []string{"\x1b"}, []key{k(kEsc)}},
		{"방향키 나뉨", []string{"\x1b", "[", "A\x1b[B\x1bOC\x1b[D"}, []key{k(kUp), k(kDown), k(kRight), k(kLeft)}},
		{"그 밖의 키", []string{"\x1b[5~\x1b[6~\x1b[3~\x7f\x08\x03\x15"}, []key{k(kPgUp), k(kPgDn), k(kDel), k(kBack), k(kBack), k(kCtrlC), k(kCtrlU)}},
		{"모르는 열은 버림", []string{"\x1b[99;5zq"}, []key{r('q')}},
		{"붙여넣기", []string{"\x1b[200~a\r\nb\rc\td\n\x03\x1b[201~x"}, []key{p("a\nb\nc\td\n\x03"), r('x')}},
		{"붙여넣기 나뉨", []string{"\x1b[2", "00~ab\x1b[20", "1~"}, []key{p("ab")}},
		{"끝 표지가 없는 붙여넣기", []string{"\x1b[200~ab"}, []key{p("ab")}},
	} {
		if got := decodeAll(c.in...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestDecodeFKeys(t *testing.T) {
	for in, n := range map[string]rune{
		// xterm SS3, CSI ~, 리눅스 콘솔
		"\x1bOR": 3, "\x1bOS": 4, "\x1b[13~": 3, "\x1b[14~": 4, "\x1b[[C": 3, "\x1b[[D": 4, "\x1b[[E": 5,
		"\x1b[15~": 5, "\x1b[17~": 6, "\x1b[18~": 7, "\x1b[19~": 8, "\x1b[20~": 9, "\x1b[24~": 12,
	} {
		want := []key{{kind: kF, r: n}, {kind: kRune, r: 'q'}}
		if got := decodeAll(in + "q"); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v, F%d", in, got, n)
		}
		if got := decodeAll(in[:2], in[2:]+"q"); !reflect.DeepEqual(got, want) {
			t.Errorf("나뉜 %q: %+v, F%d", in, got, n)
		}
	}
}

func TestCleanAndWrap(t *testing.T) {
	if got := clean("a\x1b]0;x\x07b\tc\r\u009b\u202ed"); got != "a]0;xb    cd" {
		t.Errorf("clean = %q", got)
	}
	in := "가나다라마바사 abcdefghij"
	out := wrap(in, 7)
	for _, l := range out {
		if width.String(l) > 7 {
			t.Errorf("폭 초과: %q", l)
		}
	}
	if strings.Join(out, "") != in {
		t.Errorf("wrap 이 글자를 잃었다: %q", out)
	}
	if got := wrap("", 7); len(got) != 1 || got[0] != "" {
		t.Errorf("빈 줄: %q", got)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"500": 512000, "0.5": 512, "1.5": 1536, "500M": 500, "500m": 500, "500Mi": 500, "10G": 10240, "10g": 10240, "1.5Gi": 1536, "1T": 1 << 20, " 20 G ": 20480} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "0", "0M", "0.5M", "-1", "abc", "10K", "1e3", "999999999T"} {
		if got, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) = %d, 오류여야 한다", in, got)
		}
	}
}

// 칸에 보이는 글은 단위가 붙고, 다시 읽으면 같은 값이다.
func TestSizeText(t *testing.T) {
	for n, want := range map[int64]string{1: "1M", 500: "500M", 1000: "1000M", 1024: "1G", 1536: "1536M", 30720: "30G", 1 << 20: "1024G"} {
		got := sizeText(n)
		if back, err := parseSize(got); got != want || err != nil || back != n {
			t.Errorf("sizeText(%d) = %q, 다시 읽으면 %d %v", n, got, back, err)
		}
	}
}

func TestSizeNote(t *testing.T) {
	for in, want := range map[string]string{"500": "= 500G ", " 20 ": "= 20G ", "1.5": "= 1536M "} {
		if got := sizeNote(in); !strings.HasPrefix(got, want) || !strings.Contains(got, "500M") {
			t.Errorf("sizeNote(%q) = %q", in, got)
		}
	}
	for _, in := range []string{"", "0", "1.", "abc", "500M", "20G", "1T"} {
		if got := sizeNote(in); got != "" {
			t.Errorf("sizeNote(%q) = %q, 빈 글이어야 한다", in, got)
		}
	}
}

func TestRootOnly(t *testing.T) {
	orig := []kspart.Part{{Mount: "/boot", SizeMiB: 500}, {Mount: "/", SizeMiB: 30720}, {Mount: "/var", SizeMiB: 100}}
	cur := []kspart.Part{{Mount: "/boot", SizeMiB: 1024}, {Mount: "/var", SizeMiB: 100, Rest: true}}
	got := rootOnly(cur, orig)
	want := []kspart.Part{{Mount: "/boot", SizeMiB: 1024}, {Mount: "/", SizeMiB: 30720, Rest: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rootOnly = %+v", got)
	}
	if got := rootOnly(nil, nil); len(got) != 1 || got[0].Mount != "/" || !got[0].Rest {
		t.Errorf("원본이 비어도 / 는 있어야 한다: %+v", got)
	}
}

func TestKorean(t *testing.T) {
	for in, want := range map[string]string{
		"stat /a/b: no such file or directory":             "stat /a/b: 파일이나 폴더가 없음",
		"ssh root@p 접속 실패: Permission denied (publickey).": "ssh root@p 접속 실패: 권한 없음 (publickey).",
		"p: exit status 2: cp: No space left on device":    "p: 종료 코드 2: cp: 저장 공간이 없음",
		"p: 시간이 지났거나 취소했습니다: context canceled":             "p: 시간이 지났거나 취소했습니다: 취소됨",
		"p: context deadline exceeded":                     "p: 시간 초과",
		"3번째 줄: %include 로 다른 파일을 읽어서":                     "3번째 줄: %include 로 다른 파일을 읽어서",
	} {
		if got := korean(in); got != want {
			t.Errorf("korean(%q) = %q, want %q", in, got, want)
		}
	}
}

// 키 안내는 맨 위에 있고, 낮고 좁은 창에서도 고른 줄과 입력 줄이 남는다.
func TestKeyBarSmallWindow(t *testing.T) {
	var out bytes.Buffer
	u := &ui{out: &out, size: func() (int, int) { return 15, 60 }}
	keys := []keyTip{tip("Space", "고르기(PXE 파일마다 하나)"), tip("F4", "전체 해제"), goTip("F12 · Enter", "미리보기"), tip("F7 · ESC", "뒤로")}
	var body []line
	for i := 0; i < 20; i++ {
		body = append(body, line{"item" + itoa(i), ""}, line{"    path", dim})
	}
	rows := func(s screen) []string {
		out.Reset()
		top := 0
		if page := u.draw(s, &top); page < 1 {
			t.Fatalf("본문 %d줄", page)
		}
		got := strings.Split(strings.TrimPrefix(out.String(), "\x1b[?25l\x1b[H"), "\r\n")
		for _, l := range got {
			if w := width.String(width.StripANSI(l)); w > 59 {
				t.Errorf("폭 %d: %q", w, l)
			}
		}
		if len(got) != 15 {
			t.Errorf("줄 수 %d", len(got))
		}
		return got
	}
	got := rows(screen{keys: keys, head: plain("제목"), body: body, sel: 39})
	if !strings.Contains(got[0], "\x1b["+keyStyle+"m Space \x1b[0m 고르기") {
		t.Errorf("첫 줄에 키 안내가 없다: %q", got[0])
	}
	all := strings.Join(got, "\n")
	if !strings.Contains(all, "\x1b["+goStyle+"m F12 · Enter ") || !strings.Contains(all, "item19") {
		t.Errorf("진행 키 또는 고른 줄이 없다: %q", all)
	}
	// 머리말이 길면 머리말을 자르고 본문을 남긴다
	long := plain("h", "h", "h", "h", "h", "h", "h", "h", "h", "h", "h", "h", "h", "h", "h")
	if all = strings.Join(rows(screen{keys: keys, head: long, body: body, foot: plain("msg"), sel: 39}), "\n"); !strings.Contains(all, "item19") || !strings.Contains(all, "msg") {
		t.Errorf("긴 머리말: %q", all)
	}
	// 본문이 없는 한 줄 입력 화면은 입력 줄이 남는다
	in := make(chan []byte, 1)
	in <- []byte("\r")
	u.in = in
	out.Reset()
	u.input(long, "", "msg", hint{what: "경로", more: []string{"예) /data"}})
	if all = out.String(); !strings.Contains(all, "> _") || !strings.Contains(all, "msg") || !strings.Contains(all, " Enter · F12 ") {
		t.Errorf("입력 화면: %q", all)
	}
}
