package main

import (
	"os"
	"strings"
)

var tsvHeader = []string{"hostname", "위치", "상태", "설정값", "인프라망", "appl설정유무", "특이사항"}

// normalizeField 는 셀 구분(탭)을 깨뜨리지 않도록 필드 내부의 탭/개행을 스페이스로 바꾼다.
func normalizeField(s string) string {
	r := strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")
	return strings.TrimSpace(r.Replace(s))
}

func formatTSV(rows [][]string) string {
	var b strings.Builder
	b.WriteString(strings.Join(tsvHeader, "\t"))
	b.WriteByte('\n')
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = normalizeField(c)
		}
		b.WriteString(strings.Join(cells, "\t"))
		b.WriteByte('\n')
	}
	return b.String()
}

// WriteTSV 는 헤더 1줄 + 행별 탭 구분 데이터를 path 에 저장한다.
func WriteTSV(path string, rows [][]string) error {
	return os.WriteFile(path, []byte(formatTSV(rows)), 0o644)
}

// WriteTSVAtomic 은 임시 파일에 먼저 쓴 뒤 Rename 으로 교체해
// 실행 중(tail/cat/head)에도 깨지지 않은 중간 결과 파일을 읽을 수 있게 한다.
func WriteTSVAtomic(path string, rows [][]string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(formatTSV(rows)), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
