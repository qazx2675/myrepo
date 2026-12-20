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

func TestColorPaths(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "run.sh"), []byte("echo"), 0755)
	in := "기타\n - [1] " + d + "\n      |_ 설명\n - [2] " + filepath.Join(d, "run.sh") + "\n - [3] /no/such/dir\n"
	out := ColorPaths(in, true)
	if !strings.Contains(out, "\x1b[1;34m"+d) || !strings.Contains(out, "\x1b[1;32m"+filepath.Join(d, "run.sh")) || !strings.Contains(out, cDim+"/no/such/dir") {
		t.Fatalf("paths: %q", out)
	}
	if ColorPaths(in, false) != in {
		t.Fatalf("plain changed")
	}
}

func TestTextWithoutToolhub(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "etc"), 0755)
	os.WriteFile(filepath.Join(d, "etc", "help.txt"), []byte("== 내 도움말\nk  v\n"), 0644)
	os.Setenv("MN_CONF", "")
	txt := Text(d, "/tmp/h", false)
	if !strings.Contains(txt, "== 내 도움말") || !strings.Contains(txt, "== 경로") || !strings.Contains(txt, filepath.Join(d, "etc", "help.txt")) {
		t.Fatalf("text: %s", txt)
	}
}
