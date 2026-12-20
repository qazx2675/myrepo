package hl

import (
	"bytes"
	"strings"
	"testing"
)

func run(f *Filter, chunks ...string) string {
	var b bytes.Buffer
	for _, c := range chunks {
		f.Process([]byte(c), &b)
	}
	f.Flush(&b)
	return b.String()
}

func TestBasic(t *testing.T) {
	var f Filter
	f.SetWords([]string{"node01"})
	got := run(&f, "ping node01 ok\n")
	want := "ping " + MatchColor + "node01\x1b[0m ok\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestSplitChunk(t *testing.T) {
	var f Filter
	f.SetWords([]string{"node01"})
	got := run(&f, "a no", "de01 b")
	if !strings.Contains(got, MatchColor+"node01") {
		t.Fatalf("split not highlighted: %q", got)
	}
	if strings.ReplaceAll(strings.ReplaceAll(got, MatchColor, ""), "\x1b[0m", "") != "a node01 b" {
		t.Fatalf("text changed: %q", got)
	}
}

func TestNoTouchEscape(t *testing.T) {
	var f Filter
	f.SetWords([]string{"31"})
	in := "\x1b[31mred\x1b[0m 31"
	got := run(&f, in)
	if !strings.HasPrefix(got, "\x1b[31mred\x1b[0m ") {
		t.Fatalf("escape modified: %q", got)
	}
	// 제어열이 청크 사이에서 잘려도 안전
	var g Filter
	g.SetWords([]string{"31"})
	got2 := run(&g, "\x1b[3", "1mred")
	if got2 != "\x1b[31mred" {
		t.Fatalf("split escape: %q", got2)
	}
}

func TestRestoreSGR(t *testing.T) {
	var f Filter
	f.SetWords([]string{"x"})
	got := run(&f, "\x1b[34mAxB\x1b[0m")
	want := "\x1b[34mA" + MatchColor + "x\x1b[0m\x1b[34mB\x1b[0m"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestOSCUntouched(t *testing.T) {
	var f Filter
	f.SetWords([]string{"title"})
	got := run(&f, "\x1b]0;my title\x07title")
	if !strings.HasPrefix(got, "\x1b]0;my title\x07") || !strings.Contains(got, MatchColor+"title") {
		t.Fatalf("osc: %q", got)
	}
}

func TestLongest(t *testing.T) {
	var f Filter
	f.SetWords([]string{"node", "node01"})
	got := run(&f, "node01")
	if got != MatchColor+"node01\x1b[0m" {
		t.Fatalf("got %q", got)
	}
}
