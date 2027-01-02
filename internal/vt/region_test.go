package vt

import (
	"strings"
	"testing"
)

// vim 8.0(RHEL 8)은 Alt-Screen 에 들어간 다음 처음 읽은 크기로 스크롤 영역을 정한다. 그 사이에 칸이 커지면
// 옛 크기의 영역이 나중에 온다. 진짜로 그 영역을 쓰면 아래가 밀려 화면이 지워진다.
func TestRegionAfterGrow(t *testing.T) {
	s := New(5, 20)
	s.Write([]byte("\x1b[?1049h"))
	s.Resize(9, 30, true)
	s.Write([]byte("\x1b[1;5r\x1b[H\x1b[2J"))
	for i := 1; i <= 9; i++ {
		if i > 1 {
			s.Write([]byte("\r\n"))
		}
		s.Write([]byte{byte('0' + i)})
	}
	if g := rows(s); g != "1 2 3 4 5 6 7 8 9" {
		t.Errorf("옛 크기의 영역으로 밀림: %s", g)
	}
	// 다시 그린 뒤의 영역은 그대로 따른다
	s.Write([]byte("\x1b[1;5r\x1b[5;1H\n"))
	if g := rows(s); g != "2 3 4 5  6 7 8 9" {
		t.Errorf("프로그램이 정한 영역을 따르지 않음: %s", g)
	}
}

func rows(s *Screen) string {
	var l []string
	for y := 0; y < s.rows; y++ {
		l = append(l, strings.TrimRight(s.Text(s.g[y].c), " "))
	}
	return strings.Join(l, " ")
}

// 끼워 넣기 모드(smir/rmir)를 쓰는 프로그램은 뒤의 글자가 밀려나기를 바란다.
func TestInsertMode(t *testing.T) {
	s := New(2, 8)
	s.Write([]byte("abcdef\r\x1b[4hXY한\x1b[4l\rZ"))
	if g := rows(s); g != "ZY한abcd " {
		t.Errorf("끼워 넣기: %q", g)
	}
	s.Write([]byte("\x1b[4h\x1b[!p\r12"))
	if g := rows(s); g != "12한abcd " {
		t.Errorf("DECSTR 뒤에도 끼워 넣음: %q", g)
	}
	s.Write([]byte("\x1b[2J\x1b[H한한한\x1b[4h\x1b[1;2Hab"))
	if g := rows(s); g != " ab 한한 " {
		t.Errorf("두 칸 글자 가운데와 줄 끝에 끼워 넣기: %q", g)
	}
}

// 커서가 영역 안에서만 도는 모드를 켜고 끄면 커서는 처음 자리로 간다.
func TestOriginHome(t *testing.T) {
	s := New(4, 8)
	s.Write([]byte("\x1b[2;3r\x1b[4;4H\x1b[?6ha\x1b[?6lb"))
	if g := rows(s); g != "b a  " {
		t.Errorf("처음 자리: %q", g)
	}
}

// 마지막 칸까지 쓴 줄 뒤의 탭·뒤로 가기는 GNOME Terminal·tmux 처럼 그 글자 뒤에서 움직인다.
func TestEdgeTabBack(t *testing.T) {
	for in, want := range map[string]string{
		"abcdefgh\tX":       "abcdefgh X",
		"abcdefgh\bX":       "abcdefgX ",
		"abcdefgh\x1b[3DX":  "abcdeXgh ",
		"abcdefg\tX":        "abcdefgX ",
		"abcdefgh\x1b[99DX": "Xbcdefgh ",
	} {
		s := New(2, 8)
		s.Write([]byte(in))
		if g := rows(s); g != want {
			t.Errorf("%q: %q, 바라는 것 %q", in, g, want)
		}
	}
}
