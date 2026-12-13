package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestScreenUnchangedFrameWritesNothing(t *testing.T) {
	u := testTUI(t, 80, 24)
	var buf bytes.Buffer
	s := &Screen{Out: &buf}
	n, _ := s.Draw(u.frame(), 80, 24)
	if n == 0 || !strings.HasPrefix(buf.String(), "\x1b[H\x1b[2J") {
		t.Fatalf("first frame must be a full redraw (%d bytes)", n)
	}
	buf.Reset()
	n, _ = s.Draw(u.frame(), 80, 24)
	if n != 0 || buf.Len() != 0 {
		t.Fatalf("unchanged frame wrote %d bytes: %q", buf.Len(), buf.String())
	}
	// a key that changes nothing (Up on the first row) also writes nothing
	send(u, key(evUp))
	n, _ = s.Draw(u.frame(), 80, 24)
	if n != 0 {
		t.Fatalf("no-op key wrote %d bytes", n)
	}
}

func TestScreenOneRowMoveWritesOnlyChangedLines(t *testing.T) {
	u := testTUI(t, 80, 24)
	var buf bytes.Buffer
	s := &Screen{Out: &buf}
	old := u.frame()
	s.Draw(old, 80, 24)
	buf.Reset()
	send(u, key(evDown))
	cur := u.frame()
	n, _ := s.Draw(cur, 80, 24)
	var changed []int
	for i := range cur {
		if cur[i] != old[i] {
			changed = append(changed, i)
		}
	}
	out := buf.String()
	if strings.Contains(out, "\x1b[2J") {
		t.Fatal("a row move must not clear the screen")
	}
	if got := strings.Count(out, "\x1b[K"); got != len(changed) {
		t.Fatalf("wrote %d lines, %d changed", got, len(changed))
	}
	for _, y := range changed {
		if !strings.Contains(out, fmt.Sprintf("\x1b[%d;1H", y+1)) {
			t.Errorf("changed line %d not written", y)
		}
	}
	// old and new selected rows (2, 3) plus the detail lines; never the header or the buttons
	for _, y := range []int{0, 1, 23} {
		if strings.Contains(out, fmt.Sprintf("\x1b[%d;1H", y+1)) {
			t.Errorf("unchanged line %d written", y)
		}
	}
	if n > 2048 {
		t.Fatalf("one row move wrote %d bytes (> 2 KB)", n)
	}
}

func TestScreenMarker(t *testing.T) {
	u := testTUI(t, 80, 24)
	var buf bytes.Buffer
	s := &Screen{Out: &buf, Mark: true}
	s.Draw(u.frame(), 80, 24)
	if !strings.HasSuffix(buf.String(), "\x1b]9999;1\a") {
		t.Fatal("first frame marker")
	}
	buf.Reset()
	s.Draw(u.frame(), 80, 24)
	if buf.String() != "\x1b]9999;2\a" {
		t.Fatalf("unchanged frame with marker: %q", buf.String())
	}
}

func TestScreenResizeFullRedraw(t *testing.T) {
	u := testTUI(t, 80, 24)
	var buf bytes.Buffer
	s := &Screen{Out: &buf}
	s.Draw(u.frame(), 80, 24)
	buf.Reset()
	u.resize(100, 30)
	s.Draw(u.frame(), 100, 30)
	if !strings.HasPrefix(buf.String(), "\x1b[H\x1b[2J") {
		t.Fatal("size change must redraw the full screen")
	}
	buf.Reset()
	s.Invalidate()
	s.Draw(u.frame(), 100, 30)
	if !strings.HasPrefix(buf.String(), "\x1b[H\x1b[2J") {
		t.Fatal("Invalidate must redraw the full screen")
	}
}

// Bytes for one ↓ in the 1000-item list: inside the window and past its bottom (the list scrolls one row).
func TestScreenDownBytes1000(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {120, 50}} {
		c := parseConf("/x/dir.conf", bigConf(1000), "/home/u")
		u := newTUI(&App{Conf: c, Rec: &Rec{}, Out: io.Discard}, sz[0], sz[1])
		var buf bytes.Buffer
		s := &Screen{Out: &buf}
		s.Draw(u.frame(), u.w, u.h)
		inside, scroll := 0, 0
		for i := 0; i < 3*u.listH; i++ {
			buf.Reset()
			top := u.top
			u.apply(key(evDown))
			n, _ := s.Draw(u.frame(), u.w, u.h)
			if u.top == top && n > inside {
				inside = n
			}
			if u.top != top && n > scroll {
				scroll = n
			}
		}
		t.Logf("%dx%d: max bytes per ↓ inside the window %d, when the list scrolls %d", sz[0], sz[1], inside, scroll)
		if inside > 2048 {
			t.Errorf("%dx%d: ↓ inside the window wrote %d bytes (> 2 KB)", sz[0], sz[1], inside)
		}
	}
}

// ---- benchmarks (plan 9: one full frame of 1000 rows <= 1 ms) ----

func bigConf(items int) string {
	var b strings.Builder
	for i := 0; i < items; i++ {
		if i%50 == 0 {
			fmt.Fprintf(&b, "[섹션%d/하위%d]\n", i/50, i/50)
		}
		if i%2 == 0 {
			fmt.Fprintf(&b, "/appl/tools/도구_%04d | 도구 %d 설명 OS 설치 모니터링\n", i, i)
		} else {
			fmt.Fprintf(&b, "tool%04d | gossh -w a \"uptime\" 예시 %d\n  두 번째 줄\n", i, i)
		}
	}
	return b.String()
}

func bigRec(tools, tasks int) string {
	var b strings.Builder
	for k := 0; k < tools; k++ {
		fmt.Fprintf(&b, "[tool%04d]\n", 2*k+1)
		for j := 0; j < tasks; j++ {
			fmt.Fprintf(&b, "Q 작업 %d 을 하려면?\nA cmd%d --opt %d\nD 설명 %d\n", j, k, j, j)
		}
	}
	return b.String()
}

func benchTUI(b *testing.B) *tui {
	c := parseConf("/x/dir.conf", bigConf(1000), "/home/u")
	r := &Rec{Path: "/x/recommend.conf", Found: true}
	r.Tools, _ = parseRecText(bigRec(50, 20), "recommend.conf")
	r.link(c)
	a := &App{Conf: c, Rec: r, Out: io.Discard}
	u := newTUI(a, 120, 50)
	u.frame()
	return u
}

func BenchmarkFullFrame1000(b *testing.B) {
	u := benchTUI(b)
	s := &Screen{Out: io.Discard}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Invalidate()
		s.Draw(u.frame(), u.w, u.h)
	}
}

func BenchmarkMoveDown1000(b *testing.B) {
	u := benchTUI(b)
	s := &Screen{Out: io.Discard}
	s.Draw(u.frame(), u.w, u.h)
	down := Event{Kind: evDown}
	home := Event{Kind: evHome}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if u.selPos == len(u.itemRows)-1 {
			u.apply(home)
		} else {
			u.apply(down)
		}
		s.Draw(u.frame(), u.w, u.h)
	}
}

func BenchmarkSearchKey1000(b *testing.B) {
	u := benchTUI(b)
	s := &Screen{Out: io.Discard}
	s.Draw(u.frame(), u.w, u.h)
	u.apply(ru('/'))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		u.apply(ru('o'))
		s.Draw(u.frame(), u.w, u.h)
		u.apply(key(evBackspace))
		s.Draw(u.frame(), u.w, u.h)
	}
}
