package main

import (
	"fmt"
	"strings"
	"testing"
)

// benchState 는 3200대 x 2계정 = 6400행 표입니다.
func benchState(tb testing.TB) *state {
	var sb strings.Builder
	sb.WriteString("hostname\tip\tvendor\tmodel\top\tmethod\tresult\trollback\tdetail\twarn\taccount\trole\n")
	res := []string{"CREATED", "PRIMARY_OK", "TIMEOUT", "AUTH_FAIL", "REJECTED", "NEED_RESET", "UNREACHABLE", "PRESENT"}
	for i := 0; i < 3200; i++ {
		for u := 1; u <= 2; u++ {
			fmt.Fprintf(&sb, "host%05d\t10.%d.%d.%d\tDell\tPowerEdge R650\tcreate\tPOST\t%s\t-\t점검 상세 메시지 %d\t-\tuser%d\tAdministrator\n",
				i, i/65536, i/256%256, i%256, res[(i+u*3)%len(res)], i, u)
		}
	}
	t, err := parse(strings.NewReader(sb.String()))
	if err != nil {
		tb.Fatal(err)
	}
	s := newState(t, ".")
	s.render(200, 50)
	return s
}

// benchKeys 는 키를 번갈아 누르며 한 번 누를 때(처리 + 그리기) 시간을 잽니다.
func benchKeys(b *testing.B, s *state, keys ...tuiKey) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.key(keys[i%len(keys)])
		s.render(200, 50)
	}
}

func BenchmarkUpDown(b *testing.B) {
	s := benchState(b)
	s.right = true
	benchKeys(b, s, tuiKey{k: tkDown}, tuiKey{k: tkUp})
}

func BenchmarkPgDn(b *testing.B) {
	s := benchState(b)
	s.right = true
	benchKeys(b, s, tuiKey{k: tkPgDn}, tuiKey{k: tkPgUp})
}

func BenchmarkLeftUpDown(b *testing.B) {
	benchKeys(b, benchState(b), tuiKey{k: tkDown}, tuiKey{k: tkUp})
}

func BenchmarkSearchTyping(b *testing.B) {
	s := benchState(b)
	s.typing, s.q = true, "host0"
	benchKeys(b, s, tuiKey{k: tkRune, r: '1'}, tuiKey{k: tkRune, r: tuiBackspace})
}
