package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAutoFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"팀 기준표.xlsx", "과거 업무량.xlsx", "시간.xlsx", "IDC_list.csv", "업무량_20261231_120000.xlsx", "~$기준표.xlsx", "메모.txt"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	got := autoFiles(dir)
	for kind, want := range map[string]string{"ref": "팀 기준표.xlsx", "hist": "과거 업무량.xlsx", "time": "시간.xlsx", "inc": "IDC_list.csv"} {
		if len(got[kind]) != 1 || got[kind][0].name != want {
			t.Errorf("%s: %v", kind, got[kind])
		}
	}
	if !looksLikeIncidents([]CSVItem{{No: "INC0012345"}}) || looksLikeIncidents([]CSVItem{{No: "디스크"}, {No: "12"}}) {
		t.Error("번호 모양")
	}
}

func TestAutoload(t *testing.T) {
	s, _, _ := newTestServer(t)
	os.WriteFile(filepath.Join(s.outDir, "기준표.xlsx"), []byte("x"), 0o600)
	csv := "a\nb\n,,INC0012345,,,,,홍길동/운영,,,디스크 교체 요청\n"
	os.WriteFile(filepath.Join(s.outDir, "ICT 목록.csv"), []byte(csv), 0o600)
	out := post(t, s, "/api/autoload", map[string]any{}, 200)
	if n := len(out["loaded"].([]any)); n != 2 {
		t.Fatalf("읽은 것: %v", out)
	}
	if s.pool.Len() != 1 {
		t.Errorf("인시던트 %d", s.pool.Len())
	}
	out = post(t, s, "/api/autoload", map[string]any{}, 200)
	if n := len(out["loaded"].([]any)); n != 0 {
		t.Errorf("두 번째: %v", out)
	}
}
