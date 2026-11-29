package report

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"excel-diff/internal/describe"
	"excel-diff/internal/diff"
	"excel-diff/internal/reader"
)

func readerCell(row *reader.Row, col int) *reader.Cell {
	if row == nil || col == 0 {
		return nil
	}
	for i := range row.Cells {
		if row.Cells[i].Col == col {
			return &row.Cells[i]
		}
	}
	return nil
}

// rowNum 은 "12" 또는 "12 (숨김)" 의 번호이며 빈칸은 0 이다.
func rowNum(t testing.TB, s string) int {
	t.Helper()
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, " (숨김)"))
	must(t, err)
	return n
}

func strike(t testing.TB, f *excelize.File, sheet, cell string) bool {
	t.Helper()
	id, err := f.GetCellStyle(sheet, cell)
	must(t, err)
	s, err := f.GetStyle(id)
	must(t, err)
	return s.Font != nil && s.Font.Strike
}

// wantState 는 변경표시 시트의 상태 칸 기대값이다(report 의 계산을 쓰지 않는다).
func wantState(sd *diff.SheetDiff, r int) (string, fill) {
	pair := sd.Rows[r]
	switch pair.Status {
	case diff.StatusAdded:
		return "추가", fillAdded
	case diff.StatusDeleted:
		return "삭제", fillDeleted
	case diff.StatusMoved:
		if pair.Changed {
			return "이동+수정", fillMoved
		}
		return "이동", fillMoved
	case diff.StatusModified:
		for _, ch := range sd.Changes {
			if c := sd.Cols[ch.Col]; ch.Row == r && c.Old > 0 && c.New > 0 && ch.Kind != diff.CellUnknown {
				return "수정", fillModified
			}
		}
		return "확인 불가", fillUnknown
	}
	return "", fillNone
}

var locExp = regexp.MustCompile(`^'((?:[^']|'')+)'!([A-Z]+)([0-9]+)$`)

// parseLoc 는 하이퍼링크 대상을 시트·열·행으로 나눈다.
func parseLoc(t testing.TB, loc string) (sheet string, col, row int) {
	t.Helper()
	m := locExp.FindStringSubmatch(loc)
	if m == nil {
		t.Fatalf("링크 대상 형식: %q", loc)
	}
	col, err := excelize.ColumnNameToNumber(m[2])
	must(t, err)
	row, err = strconv.Atoi(m[3])
	must(t, err)
	return strings.ReplaceAll(m[1], "''", "'"), col, row
}

// checkMarked 는 결과 파일의 변경표시 시트가 비교 결과를 빠짐없이 한 번씩 보여주는지 확인한다.
// 시트 이름은 접미사만 붙인 이름이어야 한다(시험 입력은 짧은 이름만 쓴다).
// grid 가 nil 이 아니면 변경 없는 칸이 원본 격자 값과 같은지도 본다(side 0 이전, 1 최신).
func checkMarked(t *testing.T, f *excelize.File, src Source, grid func(sheet string, side, row, col int) string) {
	t.Helper()
	exists := map[string]bool{}
	for _, n := range f.GetSheetList() {
		exists[n] = true
	}
	logRows, err := f.GetRows(logName)
	must(t, err)
	// itemOfLog 는 변경내역 행의 항목이다. 나뉜 항목의 이어지는 조각은 첫 조각을 돌려준다.
	itemOfLog := func(row int) *describe.Item {
		no, err := strconv.Atoi(logRows[row-1][0])
		must(t, err)
		i := no - 1
		empty := func(it *describe.Item) bool { return len(it.Rows())+len(it.Changes())+len(it.Cols()) == 0 }
		for i > 0 && empty(&src.Items[i]) && (src.Items[i].Old != describe.Ref{} || src.Items[i].New != describe.Ref{}) {
			i--
		}
		return &src.Items[i]
	}
	marked := map[string]int{} // 변경표시 시트 -> 시트 첨자
	for si := range src.Result.Sheets {
		sd := &src.Result.Sheets[si]
		name := sd.Name() + markSuffix
		if !contentChanged(sd) {
			for _, suffix := range []string{markSuffix, "_비교", "_Before", "_After"} {
				if exists[sd.Name()+suffix] {
					t.Errorf("변경 없는 시트의 결과 시트가 있음: %s", sd.Name()+suffix)
				}
			}
			continue
		}
		marked[name] = si
		rows, err := f.GetRows(name)
		must(t, err)
		if len(rows) != len(sd.Rows)+1 {
			t.Fatalf("%s: 행 %d, want %d", name, len(rows)-1, len(sd.Rows))
		}
		cell := func(col, row int) string {
			c, _ := excelize.CoordinatesToCellName(col, row)
			return c
		}
		get := func(col, row int) string {
			if r := rows[row-1]; col <= len(r) {
				return r[col-1]
			}
			return ""
		}
		// 머리 행: 최신 열 문자(삭제 열은 이전 열 문자)와 표시
		for k, c := range sd.Cols {
			letter := ""
			if c.New > 0 {
				letter, _ = excelize.ColumnNumberToName(c.New)
			} else {
				letter, _ = excelize.ColumnNumberToName(c.Old)
			}
			label := get(markFixed+1+k, 1)
			if label != letter && !strings.HasPrefix(label, letter+" (") {
				t.Errorf("%s 머리 %d: %q, want %s", name, k, label, letter)
			}
			if (c.Status == diff.StatusAdded) != strings.Contains(label, "추가") || (c.Status == diff.StatusDeleted) != strings.Contains(label, "삭제") {
				t.Errorf("%s 머리 %q 상태 %d", name, label, c.Status)
			}
		}
		changeAt := map[[2]int]*diff.CellChange{}
		for i := range sd.Changes {
			changeAt[[2]int{sd.Changes[i].Row, sd.Changes[i].Col}] = &sd.Changes[i]
		}
		seen := [2]map[int]bool{{}, {}}
		for r, pair := range sd.Rows {
			num := r + 2
			state, sf := wantState(sd, r)
			want(t, f, name, cell(1, num), state, sf)
			for s, row := range []*reader.Row{pair.Old, pair.New} {
				got := rowNum(t, get(2+s, num))
				if row == nil && got != 0 || row != nil && got != row.Num {
					t.Errorf("%s %d행: %s 행 번호 %d", name, num, [2]string{"이전", "최신"}[s], got)
				}
				if got > 0 {
					if seen[s][got] {
						t.Errorf("%s: %s %d행이 두 번 나옴", name, [2]string{"이전", "최신"}[s], got)
					}
					seen[s][got] = true
				}
			}
			// 상태 칸 링크 -> 이 행을 담은 변경내역 항목
			ok, loc, err := f.GetCellHyperLink(name, cell(1, num))
			must(t, err)
			if ok != (state != "") {
				t.Errorf("%s %d행: 상태 %q 링크 %v", name, num, state, ok)
			}
			if ok {
				ls, _, lr := parseLoc(t, loc)
				if it := itemOfLog(lr); ls != logName || it.SheetIndex != si || !slices.Contains(it.Rows(), r) {
					t.Errorf("%s %d행 링크 %s: 항목 %+v", name, num, loc, it)
				}
			}
			for k, c := range sd.Cols {
				col := markFixed + 1 + k
				at := cell(col, num)
				got := get(col, num)
				ch := changeAt[[2]int{r, k}]
				side, srcCol := 1, c.New
				var f0 fill
				switch {
				case pair.Old == nil:
					f0 = fillAdded
				case pair.New == nil:
					side, srcCol, f0 = 0, c.Old, fillDeleted
				case c.Old == 0:
					f0 = fillAdded
				case c.New == 0:
					side, srcCol, f0 = 0, c.Old, fillDeleted
				case ch != nil:
					before, after := describe.Marked(*ch)
					f0 = fillModified
					if ch.Kind == diff.CellUnknown {
						f0 = fillUnknown
					}
					want(t, f, name, at, before+" → "+after, f0)
					continue
				case pair.Status == diff.StatusMoved:
					f0 = fillMoved
				}
				if ch != nil && ch.Kind == diff.CellUnknown {
					f0 = fillUnknown
				}
				src := readerCell([]*reader.Row{pair.Old, pair.New}[side], srcCol)
				exp := ""
				if src != nil {
					exp = shown(src, ch)
				}
				want(t, f, name, at, exp, f0)
				if side == 0 && !strike(t, f, name, at) {
					t.Errorf("%s!%s 삭제 칸에 취소선 없음", name, at)
				}
				if grid != nil && srcCol > 0 {
					if row := []*reader.Row{pair.Old, pair.New}[side]; row != nil && grid(sd.Name(), side, row.Num, srcCol) != got {
						t.Errorf("%s!%s = %q, 원본 %q", name, at, got, grid(sd.Name(), side, row.Num, srcCol))
					}
				}
			}
		}
		// 원본의 모든 행이 정확히 한 번 나온다
		for s, sheet := range []*reader.Sheet{sd.Old, sd.New} {
			if sheet == nil {
				continue
			}
			for _, row := range sheet.Rows {
				if !seen[s][row.Num] {
					t.Errorf("%s: %d행 빠짐", name, row.Num)
				}
			}
			if len(seen[s]) != len(sheet.Rows) {
				t.Errorf("%s: 행 수 %d, 원본 %d", name, len(seen[s]), len(sheet.Rows))
			}
		}
	}
	// 변경내역 바로가기 -> 변경표시 시트의 해당 칸
	for i := 2; i <= len(logRows); i++ {
		ok, loc, err := f.GetCellHyperLink(logName, "I"+strconv.Itoa(i))
		must(t, err)
		it := itemOfLog(i)
		if !ok {
			if it.SheetIndex >= 0 && contentChanged(&src.Result.Sheets[it.SheetIndex]) {
				t.Errorf("변경내역 %d행 링크 없음", i)
			}
			continue
		}
		sheet, col, row := parseLoc(t, loc)
		si, found := marked[sheet]
		if !found || si != it.SheetIndex {
			t.Errorf("변경내역 %d행 링크 %s: 시트 %d", i, loc, it.SheetIndex)
			continue
		}
		sd := &src.Result.Sheets[si]
		r, k := row-2, col-markFixed-1
		hit := false
		switch {
		case row == 1 && col == 1:
			hit = it.Old == (describe.Ref{}) && it.New == (describe.Ref{})
		case row == 1:
			hit = slices.Contains(it.Cols(), k)
		case k < 0:
			hit = col == 1 && slices.Contains(it.Rows(), r)
		default:
			hit = slices.Contains(it.Rows(), r)
			for _, c := range it.Changes() {
				hit = hit || sd.Changes[c].Row == r && sd.Changes[c].Col == k
			}
		}
		if !hit {
			t.Errorf("변경내역 %d행(%s) 링크 %s 가 항목 밖", i, it.Text, loc)
		}
	}
}

// randomBooks 는 무작위 변형을 심은 이전·최신 격자이다. 첫 행은 머리글, 첫 열은 ID 이다.
func randomBooks(rng *rand.Rand) (old, new [][]any, hideRow, hideCol int) {
	nc, nr := 3+rng.IntN(5), 6+rng.IntN(30)
	value := func(r, c int) any {
		switch rng.IntN(12) {
		case 0:
			return ""
		case 1:
			return strconv.Itoa(r*10 + c)
		}
		return fmt.Sprintf("r%dc%d", r, c)
	}
	head := []any{"ID"}
	for c := 1; c < nc; c++ {
		head = append(head, fmt.Sprintf("머리%d", c))
	}
	old = [][]any{head}
	for r := 1; r < nr; r++ {
		row := []any{fmt.Sprintf("id%d", r)}
		for c := 1; c < nc; c++ {
			row = append(row, value(r, c))
		}
		old = append(old, row)
	}
	new = make([][]any, len(old))
	for r := range old {
		new[r] = slices.Clone(old[r])
	}
	for range rng.IntN(8) { // 셀 수정
		r, c := 1+rng.IntN(len(new)-1), rng.IntN(nc)
		switch v := fmt.Sprint(new[r][c]); rng.IntN(5) {
		case 0:
			new[r][c] = ""
		case 1:
			new[r][c] = v + " "
		case 2:
			new[r][c] = strings.ToUpper(v) + "x"
		default:
			new[r][c] = fmt.Sprintf("m%d", rng.IntN(1000))
		}
	}
	for range rng.IntN(3) { // 행 삭제
		if len(new) > 3 {
			i := 1 + rng.IntN(len(new)-1)
			new = slices.Delete(new, i, i+1)
		}
	}
	for n := range rng.IntN(3) { // 행 추가
		row := []any{fmt.Sprintf("new%d", n)}
		for c := 1; c < nc; c++ {
			row = append(row, fmt.Sprintf("n%d-%d", n, c))
		}
		i := 1 + rng.IntN(len(new))
		new = slices.Insert(new, i, row)
	}
	if rng.IntN(2) == 0 && len(new) > 4 { // 행 이동
		i, j := 1+rng.IntN(len(new)-1), 1+rng.IntN(len(new)-1)
		row := new[i]
		new = slices.Delete(new, i, i+1)
		new = slices.Insert(new, min(j, len(new)), row)
	}
	if rng.IntN(3) == 0 { // 열 삭제
		c := 1 + rng.IntN(nc-1)
		for r := range new {
			new[r] = slices.Delete(slices.Clone(new[r]), c, c+1)
		}
	}
	if rng.IntN(3) == 0 { // 열 추가
		c := 1 + rng.IntN(len(new[0]))
		for r := range new {
			v := any(fmt.Sprintf("q%d", r))
			if r == 0 {
				v = "새 열"
			}
			new[r] = slices.Insert(slices.Clone(new[r]), min(c, len(new[r])), v)
		}
	}
	hideRow, hideCol = rng.IntN(len(new)+3), rng.IntN(len(new[0])+3)
	return old, new, hideRow, hideCol
}

// TestMarkedRandom 은 무작위 변형에서 모든 셀 변경과 추가·삭제·이동 행이 변경표시 시트의
// 정확히 한 칸·한 행에 나오고, 변경 없는 칸은 원래 값 그대로이며, 링크가 맞는지 확인한다.
func TestMarkedRandom(t *testing.T) {
	var total diff.Summary
	defer func() {
		// 무작위 변형이 모든 종류를 한 번 이상 만들었는지
		if s := total; s.RowsAdded == 0 || s.RowsDeleted == 0 || s.RowsMoved == 0 || s.RowsModified == 0 || s.RowsMovedModified == 0 ||
			s.ColsAdded == 0 || s.ColsDeleted == 0 || s.ModifiedCells == 0 || s.AddedCells == 0 || s.DeletedCells == 0 {
			t.Errorf("변형 종류가 빠짐: %+v", s)
		}
	}()
	for seed := range 40 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewPCG(uint64(seed), 7))
			old, new, hideRow, hideCol := randomBooks(rng)
			same := [][]any{{"k", "v"}, {"1", "a"}, {"2", "b"}}
			dir := t.TempDir()
			o, n := filepath.Join(dir, "o.xlsx"), filepath.Join(dir, "n.xlsx")
			makeFile(t, o, []string{"S", "같음"}, [][][]any{old, same}, nil)
			makeFile(t, n, []string{"S", "같음"}, [][][]any{new, same}, func(f *excelize.File) {
				if hideRow > 0 && hideRow <= len(new) {
					must(t, f.SetRowVisible("S", hideRow, false))
				}
				if hideCol > 0 && hideCol <= len(new[0]) {
					name, _ := excelize.ColumnNumberToName(hideCol)
					must(t, f.SetColVisible("S", name, false))
				}
			})
			ow, err := reader.Read(o, nil)
			must(t, err)
			nw, err := reader.Read(n, nil)
			must(t, err)
			pairs := diff.DefaultPairs(ow, nw)
			res, err := diff.Compare(ow, nw, pairs, nil)
			must(t, err)
			total.RowsAdded += res.Summary.RowsAdded
			total.RowsDeleted += res.Summary.RowsDeleted
			total.RowsMoved += res.Summary.RowsMoved
			total.RowsMovedModified += res.Summary.RowsMovedModified
			total.RowsModified += res.Summary.RowsModified
			total.ColsAdded += res.Summary.ColsAdded
			total.ColsDeleted += res.Summary.ColsDeleted
			total.ModifiedCells += res.Summary.ModifiedCells
			total.AddedCells += res.Summary.AddedCells
			total.DeletedCells += res.Summary.DeletedCells
			src := Source{OldName: "o", NewName: "n", Created: time.Now(), Result: res, Items: describe.Describe(res, pairs)}
			path, err := Write(src, dir, nil)
			must(t, err)
			f, err := excelize.OpenFile(path)
			must(t, err)
			defer f.Close()
			if got := strings.Join(f.GetSheetList(), ","); contentChanged(&res.Sheets[0]) && got != "요약,S_변경표시,변경내역,S_비교,S_Before,S_After" {
				t.Fatal("시트 목록", got)
			}
			grids := map[string][2][][]any{"S": {old, new}, "같음": {same, same}}
			checkMarked(t, f, src, func(sheet string, side, row, col int) string {
				g := grids[sheet][side]
				if row > len(g) || col > len(g[row-1]) {
					return ""
				}
				return fmt.Sprint(g[row-1][col-1])
			})
		})
	}
}

// TestMarkedSpecial 은 특수 입력(숨김·추가/삭제 시트·긴 값)의 변경표시 시트를 같은 방법으로 확인한다.
func TestMarkedSpecial(t *testing.T) {
	dir := t.TempDir()
	old, new := specialFiles(t, dir)
	ow, err := reader.Read(old, nil)
	must(t, err)
	nw, err := reader.Read(new, nil)
	must(t, err)
	pairs := diff.DefaultPairs(ow, nw)
	res, err := diff.Compare(ow, nw, pairs, nil)
	must(t, err)
	src := Source{OldName: "o", NewName: "n", Created: time.Now(), Result: res, Items: describe.Describe(res, pairs)}
	// 긴 시트명은 잘려 이름이 달라지므로 짧은 이름의 시트만 남긴다
	var keep []diff.SheetPair
	for _, p := range pairs {
		if length(p.Old+p.New) < 20 {
			keep = append(keep, p)
		}
	}
	res, err = diff.Compare(ow, nw, keep, nil)
	must(t, err)
	src.Result, src.Items = res, describe.Describe(res, keep)
	path, err := Write(src, dir, nil)
	must(t, err)
	f, err := excelize.OpenFile(path)
	must(t, err)
	defer f.Close()
	checkMarked(t, f, src, nil)

	// 틀 고정: 머리 행 + 원본 머리글(1행), 필터는 원본 머리글 행부터
	p, err := f.GetPanes("요약_변경표시")
	must(t, err)
	if !p.Freeze || p.XSplit != 3 || p.YSplit != 2 {
		t.Errorf("틀 고정 %+v", p)
	}
	if c, _ := f.GetSheetProps("요약_변경표시"); c.TabColorRGB == nil || *c.TabColorRGB != markTab {
		t.Error("탭 색")
	}
	// 수정 칸은 이전(회색 취소선) → 최신(굵게)
	runs, err := f.GetCellRichText("요약_변경표시", "F3")
	must(t, err)
	if len(runs) != 3 || runs[0].Text != "10" || !runs[0].Font.Strike || runs[1].Text != " → " || runs[2].Text != "11" || !runs[2].Font.Bold {
		t.Errorf("서식 있는 글자: %+v", runs)
	}
	if !strings.Contains(allText(t, f, "요약_변경표시"), "|ctl → CTL") {
		t.Error("대소문자 변경 칸 없음")
	}
}

// TestRichMax 는 서식 있는 글자 수 한도를 넘은 칸도 같은 글자로 쓰는지 확인한다.
func TestRichMax(t *testing.T) {
	defer func(n int) { richMax = n }(richMax)
	richMax = 1
	dir := t.TempDir()
	o, n := filepath.Join(dir, "o.xlsx"), filepath.Join(dir, "n.xlsx")
	makeFile(t, o, []string{"S"}, [][][]any{{{"k", "v"}, {"1", "a"}, {"2", "b"}}}, nil)
	makeFile(t, n, []string{"S"}, [][][]any{{{"k", "v"}, {"1", "c"}, {"2", "d"}}}, nil)
	_, f := run(t, Options{OldPath: o, NewPath: n, OutDir: dir})
	want(t, f, "S_변경표시", "E3", "a → c", fillModified)
	want(t, f, "S_변경표시", "E4", "b → d", fillModified)
	if runs, _ := f.GetCellRichText("S_변경표시", "E3"); len(runs) != 3 {
		t.Error("첫 칸은 서식 있는 글자", runs)
	}
	if runs, _ := f.GetCellRichText("S_변경표시", "E4"); len(runs) > 1 {
		t.Error("한도 넘은 칸은 서식 없음", runs)
	}
	if s := allText(t, f, summaryName); !strings.Contains(s, "나머지 1칸은 취소선") {
		t.Error(s)
	}
}

// TestNoChange 는 변경 없는 시트를 만들지 않고, 모두 같아도 정상 파일을 만드는지 확인한다.
func TestNoChange(t *testing.T) {
	dir := t.TempDir()
	a := [][]any{{"k", "v"}, {"1", "a"}}
	b := [][]any{{"k", "v"}, {"1", "b"}}
	o, n := filepath.Join(dir, "o.xlsx"), filepath.Join(dir, "n.xlsx")
	makeFile(t, o, []string{"같음", "바뀜", "옛이름", "빈시트"}, [][][]any{a, a, a, nil}, nil)
	makeFile(t, n, []string{"같음", "바뀜", "새이름", "빈시트"}, [][][]any{a, b, a, nil}, nil)
	ow, err := reader.Read(o, nil)
	must(t, err)
	nw, err := reader.Read(n, nil)
	must(t, err)
	pairs := []diff.SheetPair{{Old: "같음", New: "같음"}, {Old: "바뀜", New: "바뀜"}, {Old: "옛이름", New: "새이름"}, {Old: "빈시트", New: "빈시트"}}
	res, err := diff.Compare(ow, nw, pairs, nil)
	must(t, err)
	src := Source{OldName: "o", NewName: "n", Created: time.Now(), Result: res, Items: describe.Describe(res, pairs)}
	path, err := Write(src, dir, nil)
	must(t, err)
	f, err := excelize.OpenFile(path)
	must(t, err)
	defer f.Close()
	if got := strings.Join(f.GetSheetList(), ","); got != "요약,바뀜_변경표시,변경내역,바뀜_비교,바뀜_Before,바뀜_After" {
		t.Fatal("시트 목록", got)
	}
	checkMarked(t, f, src, nil)
	summary := allText(t, f, summaryName)
	for _, s := range []string{"같음|변경 없음", "바뀜|수정 1행|변경표시 보기", "새이름|시트 이름 변경 '옛이름' → '새이름' · 내용 변경 없음", "빈시트|변경 없음", "전체 변경내역"} {
		if !strings.Contains(summary, s) {
			t.Errorf("요약에 %q 없음\n%s", s, summary)
		}
	}
	// 이름만 바뀐 시트의 항목은 갈 시트가 없어 바로가기가 없다
	rows, err := f.GetRows(logName)
	must(t, err)
	for i, r := range rows[1:] {
		ok, _, _ := f.GetCellHyperLink(logName, "I"+strconv.Itoa(i+2))
		if strings.Contains(r[7], "시트 이름 변경") == ok {
			t.Errorf("변경내역 %d행 링크 %v: %v", i+2, ok, r)
		}
	}
	// 요약 바로가기
	ok, loc, err := f.GetCellHyperLink(summaryName, "C12")
	must(t, err)
	if v := value(t, f, summaryName, "A12"); !ok || loc != "'바뀜_변경표시'!A1" || v != "바뀜" {
		t.Error("요약 바로가기", v, ok, loc)
	}

	// 모두 같으면 요약과 빈 변경내역만 있다
	same, err := diff.Compare(ow, ow, diff.DefaultPairs(ow, ow), nil)
	must(t, err)
	path, err = Write(Source{OldName: "o", NewName: "o", Created: time.Now().Add(time.Second), Result: same, Items: describe.Describe(same, nil)}, dir, nil)
	must(t, err)
	g, err := excelize.OpenFile(path)
	must(t, err)
	defer g.Close()
	if got := strings.Join(g.GetSheetList(), ","); got != "요약,변경내역" {
		t.Fatal("시트 목록", got)
	}
	if s := allText(t, g, summaryName); !strings.Contains(s, "변경 사항이 없습니다.") || strings.Contains(s, "변경표시 보기") {
		t.Error(s)
	}
}

// TestLogHeight 는 아주 긴 값의 변경내역 행 높이를 제한하되 값은 자르지 않는지 확인한다.
func TestLogHeight(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("긴 값 ", 3000)
	o, n := filepath.Join(dir, "o.xlsx"), filepath.Join(dir, "n.xlsx")
	makeFile(t, o, []string{"S"}, [][][]any{{{"k", "v"}, {"1", "a"}, {"2", "b"}}}, nil)
	makeFile(t, n, []string{"S"}, [][][]any{{{"k", "v"}, {"1", long}, {"2", "c"}}}, nil)
	_, f := run(t, Options{OldPath: o, NewPath: n, OutDir: dir})
	rows, err := f.GetRows(logName)
	must(t, err)
	for i, r := range rows[1:] {
		h, err := f.GetRowHeight(logName, i+2)
		must(t, err)
		switch {
		case r[6] == long:
			if h != logMaxLines*logLineHight {
				t.Error("긴 값 행 높이", h)
			}
		case h == logMaxLines*logLineHight:
			t.Error("짧은 값 행 높이를 고정함", r)
		}
	}
	if !strings.Contains(allText(t, f, logName), long) {
		t.Error("긴 값이 잘림")
	}
}
