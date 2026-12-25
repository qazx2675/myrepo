package main

import (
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
	for in, want := range map[string]int64{"500": 500, "500M": 500, "10G": 10240, "10g": 10240, "1.5Gi": 1536, "1T": 1 << 20, " 20 G ": 20480} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "0", "-1", "abc", "10K", "1e3", "999999999T"} {
		if got, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) = %d, 오류여야 한다", in, got)
		}
	}
}

func TestSetRest(t *testing.T) {
	rows := []kspart.Part{{Mount: "/", SizeMiB: 1, Rest: true}, {Mount: "/var", SizeMiB: 1, Rest: true}, {Mount: "/tmp", SizeMiB: 500}}
	var asked []string
	got, ok := setRest(rows, 2, func(p kspart.Part) (int64, bool) {
		asked = append(asked, p.Mount)
		return 1000, true
	})
	want := []kspart.Part{{Mount: "/", SizeMiB: 1000}, {Mount: "/var", SizeMiB: 1000}, {Mount: "/tmp", SizeMiB: 500, Rest: true}}
	if !ok || !reflect.DeepEqual(got, want) || strings.Join(asked, ",") != "/,/var" {
		t.Errorf("setRest = %+v %v, 물은 행 %v", got, ok, asked)
	}
	if _, ok := setRest(rows, 2, func(kspart.Part) (int64, bool) { return 0, false }); ok || !rows[0].Rest || rows[2].Rest {
		t.Errorf("취소하면 그대로여야 한다: %+v", rows)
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

func TestCheckRows(t *testing.T) {
	for _, c := range []struct {
		rows []kspart.Part
		want string
	}{
		{[]kspart.Part{{Mount: "/", Rest: true}}, ""},
		{[]kspart.Part{{Mount: "/", SizeMiB: 10}}, "하나"},
		{[]kspart.Part{{Mount: "/", Rest: true}, {Mount: "/var", Rest: true}}, "하나"},
		{[]kspart.Part{{Mount: "/var", Rest: true}}, "/ 행"},
	} {
		if got := checkRows(c.rows); (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("checkRows(%+v) = %q", c.rows, got)
		}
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
