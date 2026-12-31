package main

import (
	"testing"
	"time"
)

// 분리 창이 없어도 창 설정 요청은 받아들이고, 분리 화면 파일은 내려 준다. 진짜 창 모양은 Windows 에서만 확인할 수 있다.
func TestDetailWindow(t *testing.T) {
	s, _, _ := newTestServer(t)
	post(t, s, "/api/window", map[string]any{"top": true, "alpha": 70}, 200)
	post(t, s, "/api/window", map[string]any{"top": false, "alpha": 999}, 200)
	time.Sleep(400 * time.Millisecond)
	if h := findDetailWindow(); h != 0 {
		t.Errorf("창이 없어야 한다: %d", h)
	}
	for _, p := range []string{"/detail.html", "/detail.js", "/detail.css"} {
		if w := do(s, "GET", p, "", nil); w.Code != 200 || w.Header().Get("Content-Type") == "" {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
}
