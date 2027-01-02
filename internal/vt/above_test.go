package vt

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// 밀려난 줄의 번호(Gone)로 찾은 줄이 화면에 있을 때와 같은지 본다: 접힌 줄, 두 칸 글자, 탭, 색, 빈 줄을 섞는다.
func TestAboveRows(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	s := New(6, 20)
	seen := map[int]string{}
	look := func() {
		for y := 0; y < 6; y++ {
			c, _ := s.Row(y)
			seen[s.Gone+y] = strings.TrimRight(s.Text(c), " ")
		}
	}
	for i := 0; i < 400; i++ {
		l := ""
		for n := r.Intn(30); n > 0; n-- {
			l += []string{"a", "한", " ", "\t", "\x1b[31mb", "\x1b[0mc", "xyz"}[r.Intn(7)]
		}
		for _, c := range l + fmt.Sprintf("%d\r\n", i) {
			s.Write([]byte(string(c)))
			look()
		}
	}
	n := s.Gone
	s.Above(1<<30, func(c []Cell, _ bool) {
		n--
		if g := strings.TrimRight(s.Text(c), " "); g != seen[n] {
			t.Fatalf("%d 번째 줄 %q, 화면에서는 %q", n, g, seen[n])
		}
	})
	if n != 0 {
		t.Errorf("줄 수가 %d 만큼 다르다", n)
	}
}
