package guide

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultMatchesShare(t *testing.T) {
	b, err := os.ReadFile("../../share/etc/help.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != DefaultHelp {
		t.Fatal("internal/guide/default.go 와 share/etc/help.txt 가 다릅니다")
	}
}

func TestRender(t *testing.T) {
	out := RenderHelp("# 주석\n== 제목\nCtrl+R      기록 검색\n색  @DIR 끝\n", false)
	if strings.Contains(out, "주석") || !strings.Contains(out, "== 제목") || !strings.Contains(out, "기록 검색") || !strings.Contains(out, "[폴더/]") {
		t.Fatalf("render: %q", out)
	}
	col := RenderHelp("Ctrl+R      기록 검색\n", true)
	if !strings.Contains(col, cKey+"Ctrl+R") {
		t.Fatalf("color: %q", col)
	}
}

func TestTextAndFull(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "etc"), 0755)
	help := filepath.Join(d, "etc", "help.txt")
	os.WriteFile(help, []byte("== 입력 편집\na  편집설명\n== 도구\nmn  경로 이동\n== 안전\nb  안전설명\n"), 0644)
	t.Setenv("GOSH_HELP", "")
	txt := Text(d, "/tmp/h", false)
	if !strings.Contains(txt, "경로 이동") || !strings.Contains(txt, More+"\n== 도구") {
		t.Fatalf("F2: %s", txt)
	}
	for _, no := range []string{"편집설명", "안전설명", "== 경로", "== 설정 파일"} {
		if strings.Contains(txt, no) {
			t.Errorf("F2 에 %q 가 남음:\n%s", no, txt)
		}
	}
	full := Full(d, "/tmp/h", false)
	for _, want := range []string{"편집설명", "경로 이동", "안전설명", "== 설정 파일", help} {
		if !strings.Contains(full, want) {
			t.Errorf("전체 설명에 %q 없음:\n%s", want, full)
		}
	}
	os.WriteFile(help, []byte("== 내 도움말\nk  v\n"), 0644)
	if txt := Text(d, "/tmp/h", false); !strings.Contains(txt, "== 내 도움말") {
		t.Errorf("도구 구역이 없는 파일: %s", txt)
	}
	if got := toolsOnly(DefaultHelp); !strings.HasPrefix(got, "== 도구") || !strings.Contains(got, "kspart") || strings.Contains(got, "== Vim") {
		t.Errorf("기본본 도구 구역: %s", got)
	}
}
