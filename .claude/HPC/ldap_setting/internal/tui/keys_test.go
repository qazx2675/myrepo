package tui

import (
	"reflect"
	"strings"
	"testing"
)

func feed(chunks ...string) []Event {
	var d Decoder
	var out []Event
	for _, c := range chunks {
		out = append(out, d.Feed([]byte(c))...)
	}
	if d.Wait() > 0 {
		out = append(out, d.Flush()...)
	}
	return out
}

func TestDecoder(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []string
		want []Event
	}{
		{"글자", []string{"ab"}, []Event{{KeyText, "ab"}}},
		{"글자와 Enter", []string{"ab\r"}, []Event{{KeyText, "ab"}, {Key: KeyEnter}}},
		{"나뉜 한글", []string{"\xea", "\xb0", "\x80"}, []Event{{KeyText, "가"}}},
		{"끝나지 않은 한글", []string{"\xea\xb0"}, []Event{{KeyReject, msgBroken}}},
		{"깨진 바이트와 글자", []string{"a\xffb"}, []Event{{KeyReject, msgBroken}}},
		{"나뉜 방향키", []string{"\x1b", "[", "A"}, []Event{{Key: KeyUp}}},
		{"SS3 방향키", []string{"\x1bO", "B"}, []Event{{Key: KeyDown}}},
		{"수정 키가 붙은 방향키", []string{"\x1b[1;5C"}, []Event{{Key: KeyRight}}},
		{"Shift-Tab, Delete, PgDn", []string{"\x1b[Z\x1b[3~\x1b[6~"}, []Event{{Key: KeyShiftTab}, {Key: KeyDelete}, {Key: KeyPgDn}}},
		{"단독 Esc", []string{"\x1b"}, []Event{{Key: KeyEsc}}},
		{"Esc 두 번", []string{"\x1b\x1b"}, []Event{{Key: KeyEsc}, {Key: KeyEsc}}},
		{"Alt+글자는 무시", []string{"\x1by", "\x1b가"}, nil},
		{"모르는 열은 무시", []string{"\x1b[99~\x1b[?1;2c"}, nil},
		{"끊긴 열 뒤의 Ctrl+C", []string{"\x1b[1\x03"}, []Event{{Key: KeyCtrlC}}},
		{"Ctrl+Z 는 쓰지 않는 키", []string{"\x1a"}, []Event{{Key: KeyControl}}},
		{"붙여넣기", []string{"\x1b[200~a b\x1b[201~"}, []Event{{KeyPaste, "a b"}}},
		{"나뉜 붙여넣기", []string{"\x1b[20", "0~ab\x1b", "[2", "01~\r"}, []Event{{KeyPaste, "ab"}, {Key: KeyEnter}}},
		{"붙여넣기 안의 제어문자는 그대로 전달", []string{"\x1b[200~a\r\x03\x1b[A\x1b[201~"}, []Event{{KeyPaste, "a\r\x03\x1b[A"}}},
		{"끝나지 않은 붙여넣기", []string{"\x1b[200~abc"}, []Event{{KeyReject, msgPasteCut}}},
		{"너무 긴 붙여넣기", []string{"\x1b[200~" + strings.Repeat("x", pasteMax), "y", "\x1b[201~"}, []Event{{KeyReject, msgPasteBig}}},
		{"표시 없는 여러 줄", []string{"reboot\rhalt\r"}, []Event{{KeyReject, msgMultiLine}}},
		{"표시 없는 긴 한 줄과 Enter", []string{"\rabcdefghijklmnop"}, []Event{{KeyReject, msgMultiLine}}},
		{"글자 뒤의 제어문자가 섞인 큰 덩어리", []string{"abcdefghijklmnop\x04x"}, []Event{{KeyReject, msgMultiLine}}},
		// 화면이 늦어 키 여러 개가 한 번에 읽힌 작은 덩어리는 버리지 않고 키 하나씩 나눕니다.
		{"늦게 읽힌 짧은 키들", []string{"y\ry"}, []Event{{KeyText, "y"}, {Key: KeyEnter}, {KeyText, "y"}}},
		{"Enter 뒤의 글자", []string{"\ny"}, []Event{{Key: KeyEnter}, {KeyText, "y"}}},
		{"글자 뒤의 제어문자", []string{"abc\x04"}, []Event{{KeyText, "a"}, {KeyText, "b"}, {KeyText, "c"}, {Key: KeyRemove}}},
		{"탭으로 나뉜 글자", []string{"a\tb"}, []Event{{KeyText, "a"}, {Key: KeyTab}, {KeyText, "b"}}},
		{"미리보기 키 연타", []string{"\tii\t"}, []Event{{Key: KeyTab}, {KeyText, "i"}, {KeyText, "i"}, {Key: KeyTab}}},
		{"지우고 다시 쓰기", []string{"ab\x7fc"}, []Event{{KeyText, "ab"}, {Key: KeyBackspace}, {KeyText, "c"}}},
	} {
		if got := feed(c.in...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, 기대 %+v", c.name, got, c.want)
		}
	}
}

// 어떻게 나뉘어 도착해도 이스케이프 열과 붙여넣기는 글자로 새지 않아야 합니다.
func TestDecoderEverySplit(t *testing.T) {
	const in = "\x1b[A\x1b[200~가=#\x1b[201~\x1b[6~"
	want := []Event{{Key: KeyUp}, {KeyPaste, "가=#"}, {Key: KeyPgDn}}
	for i := 1; i < len(in); i++ {
		for j := i; j < len(in); j++ {
			if got := feed(in[:i], in[i:j], in[j:]); !reflect.DeepEqual(got, want) {
				t.Fatalf("%d, %d 에서 나눔: %+v", i, j, got)
			}
		}
	}
}

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{
		"abc": 3, "가나": 4, "a가": 3,
		"e\xcc\x81":                            1, // 결합 문자
		"\xe1\x84\x92\xe1\x85\xa1\xe1\x86\xab": 2, // 자모로 나뉜 한글
	} {
		if got := width(s); got != want {
			t.Errorf("width(%q) = %d, 기대 %d", s, got, want)
		}
	}
	if got := cut("가나다", 5); got != "가나>" {
		t.Errorf("cut = %q", got)
	}
	if got := cut("가나다", 4); width(got) > 4 || !strings.HasSuffix(got, ">") {
		t.Errorf("두 칸 글자의 중간에서 자르면 안 됩니다: %q", got)
	}
	long := strings.Repeat("가나다 abc ", 30)
	for w := 5; w < 60; w++ {
		for _, l := range wrap(long, w, "  ") {
			if width(l) > w {
				t.Fatalf("wrap(%d): %q", w, l)
			}
		}
	}
	if got := strings.Join(wrap("한글 설명을 나눕니다", 11, ""), "|"); got != "한글 설명을|나눕니다" {
		t.Errorf("공백에서 나눠야 합니다: %q", got)
	}
	// 커서가 어디에 있어도 칸의 폭이 같고 커서가 칸 안에 있어야 합니다.
	val := []rune("ab가나cd다라efgh마바")
	for w := 6; w < 30; w++ {
		for cur := 0; cur <= len(val); cur++ {
			s, col := window(val, cur, w)
			if width(s) != w || col < 0 || col >= w {
				t.Fatalf("window(cur=%d, w=%d) = %q(%d), %d", cur, w, s, width(s), col)
			}
			if cur < len(val) && !strings.ContainsRune(s, val[cur]) {
				t.Fatalf("커서가 놓인 글자가 보이지 않습니다: cur=%d w=%d %q", cur, w, s)
			}
		}
	}
}
