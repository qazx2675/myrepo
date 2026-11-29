package report

import (
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"excel-diff/internal/describe"
	"excel-diff/internal/diff"
	"excel-diff/internal/reader"
)

func TestSummaryWording(t *testing.T) {
	sheet := func(name string, rows ...[]string) reader.Sheet {
		s := reader.Sheet{Name: name}
		for i, r := range rows {
			row := reader.Row{Num: i + 1}
			for c, v := range r {
				row.Cells = append(row.Cells, reader.Cell{Col: c + 1, Key: v, Display: v, Unknown: v == "?"})
			}
			s.Rows = append(s.Rows, row)
		}
		return s
	}
	head := []string{"이름", "값"}
	old := &reader.Workbook{Sheets: []reader.Sheet{
		sheet("S", head, []string{"가", "1"}, []string{"나", "2"}), sheet("삭", head), sheet("빈삭")}}
	new := &reader.Workbook{Sheets: []reader.Sheet{
		sheet("S", head, []string{"가", "?"}, []string{"나", "3"}), sheet("새", head, head), sheet("빈추")}}
	pairs := []diff.SheetPair{{Old: "S", New: "S"}, {New: "새"}, {New: "빈추"}, {Old: "삭"}, {Old: "빈삭"}}
	res, err := diff.Compare(old, new, pairs, nil)
	must(t, err)
	path, err := Write(Source{OldName: "o", NewName: "n", Created: time.Now(), Result: res, Items: describe.Describe(res, pairs)}, t.TempDir(), nil)
	must(t, err)
	f, err := excelize.OpenFile(path)
	must(t, err)
	defer f.Close()
	summary := allText(t, f, summaryName)
	for _, s := range []string{"S|수정 1행 · 확인 불가 1행 · 값 확인 불가 셀 1|", "빈추|시트 추가 (0행)", "빈삭|시트 삭제 (0행)", "(빈 시트라 만들지 않음)"} {
		if !strings.Contains(summary, s) {
			t.Errorf("요약에 %q 없음\n%s", s, summary)
		}
	}
	if strings.Contains(summary, "내용 변경 없음") || strings.Contains(summary, "내용 변경이 없어") {
		t.Error("추가·삭제 시트에 변경 없음 문구\n" + summary)
	}
	_, section, _ := strings.Cut(summary, "시트·열 변화")
	section, _, _ = strings.Cut(section, "비교에서 제외한 시트")
	for _, s := range []string{"시트 '새' 추가 (2개 행)", "시트 '빈추' 추가 (0개 행)", "시트 '삭' 삭제 (1개 행)", "시트 '빈삭' 삭제 (0개 행)"} {
		if n := strings.Count(section, s); n != 1 {
			t.Errorf("시트·열 변화에 %q %d번\n%s", s, n, section)
		}
	}
}
