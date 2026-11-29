package diff

import (
	"fmt"
	"slices"
	"testing"

	"excel-diff/internal/reader"
)

func replaceBook(rows [][]string) *reader.Workbook {
	s := reader.Sheet{Name: "S"}
	for i, r := range rows {
		row := reader.Row{Num: i + 1}
		for c, v := range r {
			if v != "" {
				row.Cells = append(row.Cells, reader.Cell{Col: c + 1, Key: v, Display: v})
			}
		}
		s.Rows = append(s.Rows, row)
	}
	return &reader.Workbook{Sheets: []reader.Sheet{s}}
}

func replaceRows(title, header, prefix string) [][]string {
	rows := [][]string{{title}, {"No", header, "이름", "수량"}}
	for i := range 60 {
		rows = append(rows, []string{fmt.Sprintf("S-%03d", i), fmt.Sprintf("%s-%d", prefix, i%7), fmt.Sprintf("srv%d", i), fmt.Sprint(100 + i)})
	}
	return rows
}

func TestTitleAndReplacedColumn(t *testing.T) {
	old := replaceBook(replaceRows("목록 (10월)", "랙번호", "R"))
	new := replaceBook(replaceRows("목록 (11월)", "환경", "E"))
	res, err := Compare(old, new, DefaultPairs(old, new), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := res.Summary
	if s.RowsAdded != 0 || s.RowsDeleted != 0 {
		t.Errorf("제목 행은 수정이어야 함: %+v", s)
	}
	if s.ColsAdded != 1 || s.ColsDeleted != 1 || s.ModifiedCells != 1 {
		t.Errorf("같은 자리 열 교체는 삭제 + 추가여야 함: %+v", s)
	}
}

// 머리글만 바뀐 열과, 머리글은 같고 값이 모두 바뀐 열은 수정이다.
func TestRenamedOrRewrittenColumnStays(t *testing.T) {
	old := replaceBook(replaceRows("목록", "랙번호", "R"))
	for name, new := range map[string]*reader.Workbook{
		"머리글": replaceBook(replaceRows("목록", "랙", "R")),
		"값":   replaceBook(replaceRows("목록", "랙번호", "E")),
	} {
		res, err := Compare(old, new, DefaultPairs(old, new), nil)
		if err != nil {
			t.Fatal(err)
		}
		if s := res.Summary; s.ColsAdded != 0 || s.ColsDeleted != 0 {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

// 머리글 행 아래에서 식별 열 칸만 있는 행이 다른 ID 로 바뀌면 삭제 + 추가이고,
// 식별 열이 아닌 열의 구분 줄은 내용이 바뀌면 수정이다.
func TestSingleCellRowBelowHeader(t *testing.T) {
	for _, c := range []struct {
		name                     string
		col                      int
		added, deleted, modified int
	}{{"ID만 있는 행", 0, 1, 1, 0}, {"구분 줄", 1, 0, 0, 1}} {
		book := func(v string) *reader.Workbook {
			rows := replaceRows("목록", "랙번호", "R")
			row := make([]string, 4)
			row[c.col] = v
			return replaceBook(slices.Insert(rows, 30, row))
		}
		old, new := book("S-900"), book("S-901")
		res, err := Compare(old, new, DefaultPairs(old, new), nil)
		if err != nil {
			t.Fatal(err)
		}
		if s := res.Summary; s.RowsAdded != c.added || s.RowsDeleted != c.deleted || s.RowsModified != c.modified {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
}
