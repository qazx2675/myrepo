package main

import (
	"fmt"
	"os"
	"strings"
)

// stdVal 은 -std 파일에 적은 호스트 한 대의 정상값(커널 버전, H/T 상태).
type stdVal struct {
	Kernel string // 예: 4.18.0-553.el8
	HT     string // "ON" 또는 "OFF"(대문자로 맞춰 둔다)
}

// parseStdFile 은 정상값 파일을 읽는다. 한 줄에 "hostname 커널버전 ON|OFF"(공백·탭 구분).
// 빈 줄과 # 로 시작하는 줄은 건너뛴다. 키는 호스트 이름(소문자).
// 필드 수가 3이 아니거나 H/T 가 ON/OFF 가 아니거나 같은 호스트가 또 나오면 "<파일>:<줄번호>: ..." 오류.
func parseStdFile(path string) (map[string]stdVal, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string]stdVal{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("%s:%d: 'hostname 커널버전 ON|OFF' 형식이 아닙니다(필드 %d개): %s", path, i+1, len(f), line)
		}
		ht := strings.ToUpper(f[2])
		if ht != "ON" && ht != "OFF" {
			return nil, fmt.Errorf("%s:%d: H/T 는 ON 또는 OFF 여야 합니다: %s", path, i+1, f[2])
		}
		key := strings.ToLower(f[0])
		if _, dup := m[key]; dup {
			return nil, fmt.Errorf("%s:%d: 같은 호스트가 또 있습니다: %s", path, i+1, f[0])
		}
		m[key] = stdVal{Kernel: f[1], HT: ht}
	}
	return m, nil
}

// stdNote 는 실제 값(os=커널, ht=H/T)을 정상값 v 와 비교한 비고 문구를 돌려준다. 맞거나 ok 가 false(파일에 없는 호스트)면 "".
// 실제 값이 "-"(못 얻음)인 항목은 불일치가 아니라 확인불가로 적는다. 문구에 '|' 는 쓰지 않는다.
func stdNote(v stdVal, ok bool, os, ht string) string {
	if !ok {
		return ""
	}
	var bad, unk []string
	if os == "-" {
		unk = append(unk, "커널")
	} else if os != v.Kernel {
		bad = append(bad, "커널 기대 "+v.Kernel+" 실제 "+os)
	}
	if ht == "-" {
		unk = append(unk, "H/T")
	} else if !strings.EqualFold(ht, v.HT) {
		bad = append(bad, "H/T 기대 "+v.HT+" 실제 "+ht)
	}
	switch {
	case len(bad) > 0 && len(unk) > 0:
		return "정상값 불일치(" + strings.Join(bad, ", ") + "), 확인불가(" + strings.Join(unk, ", ") + ")"
	case len(bad) > 0:
		return "정상값 불일치(" + strings.Join(bad, ", ") + ")"
	case len(unk) > 0:
		return "정상값 확인불가(" + strings.Join(unk, ", ") + ")"
	}
	return ""
}

// stdNoteFor 는 판정 결과 한 줄의 정상값 비고. 상태가 완료가 아니거나 std 가 비어 있으면 "".
func (r hostResult) stdNoteFor(std map[string]stdVal) string {
	if r.Status != stDone || len(std) == 0 {
		return ""
	}
	v, ok := std[strings.ToLower(r.Host)]
	return stdNote(v, ok, r.OS, r.HT)
}
