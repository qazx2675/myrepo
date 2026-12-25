package main

import (
	"strings"
	"testing"
)

func TestFootLinesFit(t *testing.T) {
	for _, w := range []int{39, 59, 79, 119} {
		lines := footLines(w)
		for _, l := range lines {
			if tuiStrWidth(l) > w {
				t.Errorf("w=%d 넘침: %q", w, l)
			}
			if p := paintGroups(l); p == l {
				t.Errorf("w=%d 색이 안 입혀짐: %q", w, l)
			}
		}
		if w >= 79 && len(lines) != len(footGroups) {
			t.Errorf("w=%d 줄 수 %d: %q", w, len(lines), lines)
		}
	}
	if !strings.Contains(strings.Join(footLines(79), "\n"), "R 전체 재실행") {
		t.Error("R 안내가 없음")
	}
}
