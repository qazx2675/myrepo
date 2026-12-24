package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"biostool/internal/uitext"
)

// help/*.txt 는 testcase/help_examples.py 가 실제 화면에서 만든다. 결과 코드 이름을 바꾸고 예시를 다시 만들지 않으면 여기서 걸린다.
func TestHelpExamplesFresh(t *testing.T) {
	fs, _ := filepath.Glob("../../help/*.txt")
	if len(fs) < 20 {
		t.Fatalf("예시 파일이 %d개뿐", len(fs))
	}
	for _, f := range fs {
		b, err := os.ReadFile(f)
		must(t, err)
		s := string(b)
		if !strings.HasPrefix(s, "실행 결과 예시: 모의 서버로 실행한 결과입니다\n") || strings.Contains(s, "127.0.0.") || strings.Contains(s, "/tmp/") {
			t.Errorf("%s: 머리말이 없거나 시험 주소가 남음", f)
		}
		if strings.HasSuffix(f, "opt-auto-check.txt") { // 파일로 받는 결과라 코드 그대로
			continue
		}
		for _, names := range []map[string]string{uitext.Names, uitext.AcctNames} {
			for code := range names {
				if strings.Contains(code, "_") && strings.Contains(strings.ReplaceAll(s, "("+code+")", ""), code) || strings.Contains(s, "[OK]") || strings.Contains(s, "difference") {
					t.Fatalf("%s: 화면에 없는 코드 %s — python3 testcase/help_examples.py update", f, code)
				}
			}
		}
	}
}
