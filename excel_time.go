package main

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	ole "github.com/go-ole/go-ole"
)

// 처리시간 칸, 기준표 시트, 날짜별 통계를 결과 파일에 쓰는 부분이다.
// 함수나 통계를 쓰지 못해도 내보내기는 끝나야 하므로, 여기서는 오류 대신 경고(한글)를 모아 돌려준다.

const (
	statsFirstCol   = 11   // K. 통계는 J 를 비우고 K 부터 쓴다
	statsGrowRows   = 2000 // 쓴 행 아래로 더 늘 수 있는 행 수
	statsSpareDates = 31   // 쓴 날짜 뒤에 함수를 미리 두는 줄 수
	maxWarnings     = 12

	xlExpression = 2
	statsDateFmt = "yyyy-mm-dd"
	targetFill   = 0xF7EBDD // #DDEBF7 (BGR)
	headerFill   = 0xEFEFEF
	redFont      = 0x0000C0
)

// ---------- 엑셀 없이 시험할 수 있는 함수 ----------

// statsStart 는 통계가 시작할 열이다. 쓰인 마지막 열 다음에 빈 열을 하나 둔다. 표(A~I) 오른쪽이 비어 있으면 K 다.
func statsStart(usedCols int) int { return max(statsFirstCol, usedCols+2) }

// statsFormulas 는 날짜별 통계 rows 줄의 함수다. 열은 날짜, 건수, 합계(분), 부족(분), 시간 없음 순이다.
// 엑셀 2019 에도 있는 함수(MINIFS, COUNTIFS, SUMIFS)만 쓰고 배열 함수는 쓰지 않는다.
// 날짜 칸은 위 칸보다 큰 가장 이른 날짜라서, 표에 날짜를 더해도 순서대로 나온다. 날짜가 없는 줄은 빈 칸이다.
func statsFormulas(dateCol, timeCol, statsCol int, first, last, rows int, target string) [][]any {
	d := fmt.Sprintf("$%s$%d:$%s$%d", colName(dateCol), first, colName(dateCol), last)
	t := fmt.Sprintf("$%s$%d:$%s$%d", colName(timeCol), first, colName(timeCol), last)
	out := make([][]any, rows)
	for i := range out {
		cell := func(k int) string { return colName(statsCol+k) + strconv.Itoa(first+i) }
		date, sum := cell(0), cell(2)
		next := "=IFERROR(1/(1/MIN(" + d + ")),\"\")"
		if i > 0 {
			prev := colName(statsCol) + strconv.Itoa(first+i-1)
			next = "=IF(" + prev + "=\"\",\"\",IFERROR(1/(1/MINIFS(" + d + "," + d + ",\">\"&" + prev + ")),\"\"))"
		}
		guard := func(f string) string { return "=IF(" + date + "=\"\",\"\"," + f + ")" }
		out[i] = []any{
			next,
			guard("COUNTIFS(" + d + "," + date + ")"),
			guard("SUMIFS(" + t + "," + d + "," + date + ")"),
			guard("IF(" + sum + "<" + target + "," + target + "-" + sum + ",0)"),
			guard(cell(1) + "-COUNTIFS(" + d + "," + date + "," + t + ",\">=0\")"),
		}
	}
	return out
}

// statsRows 는 통계에 함수를 둘 줄 수다. 쓴 날짜 수에, 나중에 표에 날짜를 더할 자리를 둔다.
func statsRows(rows []OutRow) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if _, ok := dateSerial(r.Date, false); ok {
			seen[strings.TrimSpace(r.Date)] = true
		}
	}
	return len(seen) + statsSpareDates
}

// rowLabel 은 경고에 쓸 행 이름이다. 번호는 목록의 행 순서다.
func rowLabel(i int, r OutRow) string {
	if no := strings.TrimSpace(r.No); no != "" && no != "-" {
		return fmt.Sprintf("%d번째 행(%s)", i+1, no)
	}
	return fmt.Sprintf("%d번째 행", i+1)
}

func capWarnings(w []string) []string {
	if len(w) <= maxWarnings {
		return w
	}
	return append(slices.Clone(w[:maxWarnings]), fmt.Sprintf("그 밖에 %d건의 경고가 더 있습니다", len(w)-maxWarnings))
}

// refCell 은 기준표 시트에 쓸 값이다. 읽을 때 숫자였던 칸(그대로 되돌아오는 숫자 글)만 숫자로 쓰고, 나머지는 글로 쓴다.
func refCell(s string) any {
	if s == "" {
		return nil
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && strconv.FormatFloat(f, 'f', -1, 64) == s {
		return f
	}
	return "'" + s // 수식·날짜로 바뀌지 않게 글로 쓴다
}

// formulaProblem 은 함수를 쓸 수 없는 이유를 준다. 쓸 수 있으면 빈 글이다. 문자열은 화면에 그대로 보인다.
// 없는 시트를 참조하는 함수를 엑셀에 넣으면 숨은 엑셀이 파일 선택 창을 띄워 멈출 수 있어 미리 거른다.
func formulaProblem(formula, sheet string, ref *RefSheet) string {
	if err := CheckFormula(formula); err != nil {
		return err.Error()
	}
	for _, name := range FormulaSheets(formula) {
		switch {
		case ref != nil && strings.EqualFold(name, ref.Name) && strings.EqualFold(name, sheet):
			return fmt.Sprintf("기준표 시트 이름 %q 이(가) 과거 업무량 시트 이름과 같아 구분할 수 없습니다. 둘 중 하나의 이름을 바꾸세요", name)
		case strings.EqualFold(name, sheet):
		case ref != nil && strings.EqualFold(name, ref.Name):
		case ref == nil:
			return fmt.Sprintf("%q 시트를 결과 파일에 넣을 수 없습니다. 기준표 파일을 다시 읽은 뒤 만드세요", name)
		default:
			return fmt.Sprintf("%q 시트가 결과 파일에 없습니다. 함수는 기준표 시트(%s)나 업무량 시트만 참조할 수 있습니다", name, ref.Name)
		}
	}
	return ""
}

// ---------- 배열 한 번에 쓰기 ----------

var (
	procArrCreate  = oleaut32.NewProc("SafeArrayCreate")
	procArrDestroy = oleaut32.NewProc("SafeArrayDestroy")
)

type safeBound struct {
	elements uint32
	lower    int32
}

// variantArray 는 [행][열] 값을 엑셀에 줄 2차원 배열로 만든다. 값은 float64, int, string, nil(빈 칸)이다.
// 만든 배열은 부른 쪽이 VARIANT 로 감싸 ole.VariantClear 로 지운다(안의 글도 함께 지워진다). SafeArrayDestroy 를 직접 부르면 힙이 깨졌다.
func variantArray(grid [][]any) (uintptr, error) {
	rows, cols := len(grid), 0
	if rows > 0 {
		cols = len(grid[0])
	}
	if rows == 0 || cols == 0 {
		return 0, errors.New("쓸 값이 없습니다")
	}
	bounds := [2]safeBound{{uint32(rows), 1}, {uint32(cols), 1}}
	sa, _, _ := procArrCreate.Call(uintptr(ole.VT_VARIANT), 2, uintptr(unsafe.Pointer(&bounds[0])))
	if sa == 0 {
		return 0, errors.New("엑셀에 줄 배열을 만들지 못했습니다")
	}
	var data *ole.VARIANT
	if hr, _, _ := procAccessData.Call(sa, uintptr(unsafe.Pointer(&data))); hr != 0 {
		procArrDestroy.Call(sa)
		return 0, ole.NewError(hr)
	}
	cells := unsafe.Slice(data, rows*cols)
	for r, line := range grid {
		for c := 0; c < cols; c++ {
			var v any
			if c < len(line) {
				v = line[c]
			}
			cell := &cells[c*rows+r] // 첫째 차원(행)이 먼저 증가한다
			switch x := v.(type) {
			case float64:
				*cell = ole.NewVariant(ole.VT_R8, int64(math.Float64bits(x)))
			case int:
				*cell = ole.NewVariant(ole.VT_R8, int64(math.Float64bits(float64(x))))
			case string:
				*cell = ole.NewVariant(ole.VT_BSTR, int64(uintptr(unsafe.Pointer(ole.SysAllocStringLen(x)))))
			}
		}
	}
	procUnaccessData.Call(sa)
	return sa, nil
}

// putBlock 은 범위 하나에 값 격자를 한 번에 쓴다. prop 은 Value2, Formula, Formula2 다.
func putBlock(ws *ole.IDispatch, a, prop string, grid [][]any) error {
	sa, err := variantArray(grid)
	if err != nil {
		return err
	}
	v := ole.VARIANT{VT: ole.VT_ARRAY | ole.VT_VARIANT, Val: int64(sa)}
	defer ole.VariantClear(&v)
	return rangePut(ws, a, prop, &v)
}

// isUnknownName 은 엑셀 버전에 없는 속성(Formula2 등)을 불러서 난 오류인지 본다.
func isUnknownName(err error) bool {
	var oe *ole.OleError
	return errors.As(err, &oe) && uint32(oe.Code()) == 0x80020006
}

// putFormula 는 범위에 함수 격자를 쓴다. 엑셀 2021 은 Formula2 로 써야 @ 가 붙지 않는다. 없는 엑셀이면 Formula 를 쓴다.
func putFormula(ws *ole.IDispatch, a string, grid [][]any) error {
	err := putBlock(ws, a, "Formula2", grid)
	if isUnknownName(err) {
		err = putBlock(ws, a, "Formula", grid)
	}
	return err
}

// generalFormat 은 범위를 "일반" 서식으로 바꾼다. 한국어 엑셀은 General 을 받지 않고 G/표준 을 받는 경우가 있어 차례로 해 본다.
// 끝내 안 되면 정수 서식(0)으로 한다. 값은 그대로다.
func generalFormat(ws *ole.IDispatch, a string) (err error) {
	for _, f := range []string{"General", "G/표준", "0"} {
		if err = rangePut(ws, a, "NumberFormat", f); err == nil {
			return nil
		}
	}
	return err
}

// markYellow 는 칸에 확인용 노란색을 칠한다.
func markYellow(ws *ole.IDispatch, a string) error {
	return fillRange(ws, a, yellow)
}

func fillRange(ws *ole.IDispatch, a string, color int) error {
	return with(ws, "Range", func(r *ole.IDispatch) error {
		return with(r, "Interior", func(in *ole.IDispatch) error { return put(in, "Color", color) })
	}, a)
}

// markRows 는 col 열에서 idx 번째 행들(first 가 0번, 오름차순)을 노랗게 칠한다. 이어진 행은 한 번에 칠한다.
func markRows(ws *ole.IDispatch, col, first int, idx []int) error {
	for k := 0; k < len(idx); {
		e := k
		for e+1 < len(idx) && idx[e+1] == idx[e]+1 {
			e++
		}
		if err := markYellow(ws, addr(first+idx[k], col, first+idx[e], col)); err != nil {
			return err
		}
		k = e + 1
	}
	return nil
}

// calcSheet 는 시트의 함수만 다시 계산한다. 계산 방식은 바꾸지 않는다. 같이 열린 과거 파일이 느려지지 않게 한다.
func calcSheet(ws *ole.IDispatch) { call(ws, "Calculate") }

// ---------- 처리시간 칸 ----------

// writeTimes 는 처리시간 열을 쓴다. 숫자는 숫자 칸으로, 함수는 행마다 번호를 바꿔 쓴다.
// 쓸 수 없는 함수와 계산이 안 되는 함수는 칸을 비우거나 노랗게 하고 경고로 돌려준다. 내보내기는 멈추지 않는다.
func writeTimes(wb, ws *ole.IDispatch, h *header, rows []OutRow, ref *RefSheet) []string {
	first, n, col := h.bottom+1, len(rows), h.cols[colTime]
	var formulas, bad []int // bad: 노랗게 칠할 행
	for i, r := range rows {
		if strings.TrimSpace(r.Time) == "" && !r.blank() {
			bad = append(bad, i)
		}
	}
	if len(bad) == n { // 시간을 하나도 주지 않았다
		markRows(ws, col, first, bad)
		return nil
	}
	sheet := getStr(ws, "Name")
	cell := func(i int) string { return addr(first+i, col, first+i, col) }
	grid := make([][]any, n)
	for i := range grid {
		grid[i] = []any{nil}
	}
	var warns []string        // 행과 관계없는 경고
	byRow := map[int]string{} // 행마다 한 가지 경고. 행 순서로 돌려준다
	problem := func(i int, why string) {
		bad = append(bad, i)
		byRow[i] = fmt.Sprintf("%s: 처리시간을 비워 두었습니다. %s", rowLabel(i, rows[i]), why)
	}
	finish := func() []string {
		for _, i := range slices.Sorted(maps.Keys(byRow)) {
			warns = append(warns, byRow[i])
		}
		return capWarnings(warns)
	}
	needRef := false
	for i, r := range rows {
		t := strings.TrimSpace(r.Time)
		switch {
		case t == "":
		case strings.HasPrefix(t, "="):
			if why := formulaProblem(t, sheet, ref); why != "" {
				problem(i, why)
				continue
			}
			grid[i][0] = ShiftFormula(t, first+i)
			formulas = append(formulas, i)
			needRef = needRef || (ref != nil && slices.ContainsFunc(FormulaSheets(t), func(s string) bool { return strings.EqualFold(s, ref.Name) }))
		default:
			if m, ok := ParseMinutes(t); ok {
				grid[i][0] = float64(m)
			} else {
				problem(i, "분(0~1440 사이의 정수)이나 함수가 아닙니다.")
			}
		}
	}
	if needRef {
		if err := addRefSheet(wb, ws, ref); err != nil {
			for _, i := range formulas {
				grid[i][0] = nil
				problem(i, "기준표 시트를 결과 파일에 넣지 못했습니다"+comCode(err)+".")
			}
			formulas = nil
		} else if ref.Cut {
			warns = append(warns, fmt.Sprintf("기준표 시트가 커서 앞부분(%d행, %d열)만 결과 파일에 넣었습니다. 함수 결과를 확인하세요", maxRefSheetRows, maxRefSheetCols))
		}
	}

	all := addr(first, col, first+n-1, col)
	// 과거 파일의 처리시간 칸이 글이나 시간 서식이면 숫자가 글로 저장되거나 시간으로 보인다.
	if err := generalFormat(ws, all); err != nil {
		warns = append(warns, "처리시간 칸의 서식을 바꾸지 못했습니다"+comCode(err)+". 숫자가 글로 저장되었는지 확인하세요")
		return finish()
	}
	err := putFormula(ws, all, grid)
	if err != nil {
		// 엑셀이 함수 하나를 거절하면 블록 전체가 쓰이지 않는다. 숫자를 먼저 쓰고 함수를 하나씩 쓴다.
		numbers := make([][]any, n)
		for i := range numbers {
			numbers[i] = []any{grid[i][0]}
			if slices.Contains(formulas, i) {
				numbers[i][0] = nil
			}
		}
		if err2 := putBlock(ws, all, "Value2", numbers); err2 != nil {
			warns = append(warns, "처리시간을 쓰지 못했습니다"+comCode(err2)+". 결과 파일의 처리시간 열을 확인하세요")
			return finish()
		}
		var ok []int
		for _, i := range formulas {
			if err := putFormula(ws, cell(i), [][]any{{grid[i][0]}}); err != nil {
				problem(i, "엑셀이 이 함수를 받아들이지 않았습니다"+comCode(err)+".")
				continue
			}
			ok = append(ok, i)
		}
		formulas = ok
	}
	// 계산해 두어야 보호된 보기로 열어도 값이 보인다. 결과가 오류거나 숫자가 아닌 칸은 알린다.
	if len(formulas) > 0 {
		calcSheet(ws)
		if got, err := readBlock(ws, "Value2", all); err == nil {
			for _, i := range formulas {
				if f, perr := strconv.ParseFloat(cellAt(got[i], 0), 64); perr != nil || f < 0 {
					bad = append(bad, i)
					byRow[i] = fmt.Sprintf("%s: 처리시간 함수의 결과가 숫자가 아니거나 오류입니다. 날짜별 합계에서 빠집니다", rowLabel(i, rows[i]))
				}
			}
		}
	}
	slices.Sort(bad)
	markRows(ws, col, first, slices.Compact(bad))
	return finish()
}

// addRefSheet 는 기준표 시트를 업무량 시트 뒤에 같은 이름, 같은 칸 위치로 값만 넣는다. 이름과 링크는 가져오지 않는다.
func addRefSheet(wb, ws *ole.IDispatch, ref *RefSheet) error {
	err := with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
		missing := ole.VARIANT{VT: ole.VT_ERROR, Val: 0x80020004} // DISP_E_PARAMNOTFOUND: 앞의 인자를 비운다
		nws, err := getDisp(sheets, "Add", &missing, ws)
		if err != nil {
			return err
		}
		defer nws.Release()
		if err := put(nws, "Name", ref.Name); err != nil {
			call(nws, "Delete")
			return err
		}
		rows, cols := len(ref.Cells), 0
		for _, line := range ref.Cells {
			cols = max(cols, len(line))
		}
		if rows == 0 || cols == 0 {
			return nil
		}
		grid := make([][]any, rows)
		for r, line := range ref.Cells {
			grid[r] = make([]any, cols)
			for c := range grid[r] {
				grid[r][c] = refCell(cellAt(line, c))
			}
		}
		return putBlock(nws, addr(ref.Top, ref.Left, ref.Top+rows-1, ref.Left+cols-1), "Value2", grid)
	})
	call(ws, "Activate")
	return err
}

// ---------- 날짜별 통계 ----------

// writeStats 는 표 오른쪽에 날짜별 건수, 합계, 부족 시간을 쓴다. 제목 줄(h.bottom)에 제목과 목표 칸을, 그 아래에 함수 하나를 둔다.
// 부족한 날은 보여 주기만 하고 시간은 바꾸지 않는다. 함수는 쓴 행 아래로 statsGrowRows 행까지 보므로 행을 더하면 늘어난다.
func writeStats(ws *ole.IDispatch, h *header, rows []OutRow, target int) (warns []string) {
	n := len(rows)
	first, head := h.bottom+1, h.bottom
	_, used, err := usedEnd(ws)
	if err != nil {
		return []string{"날짜별 통계를 쓰지 못했습니다" + comCode(err) + ". 결과 파일에서 직접 만드세요"}
	}
	c := statsStart(used)
	if c+7 > maxSheetCol {
		return []string{"표 오른쪽에 날짜별 통계를 쓸 자리가 없어 통계를 쓰지 않았습니다"}
	}
	last := first + n + statsGrowRows - 1
	targetCell := "$" + colName(c+7) + "$" + strconv.Itoa(head)
	steps := []struct {
		name string
		do   func() error
	}{
		{"제목", func() error {
			if err := putBlock(ws, addr(head, c, head, c+4), "Value2", [][]any{{"날짜", "건수", "합계(분)", "부족(분)", "시간 없음"}}); err != nil {
				return err
			}
			if err := putBlock(ws, addr(head, c+6, head, c+7), "Value2", [][]any{{"목표(분)", float64(target)}}); err != nil {
				return err
			}
			for _, a := range []string{addr(head, c, head, c+4), addr(head, c+6, head, c+6)} {
				if err := with(ws, "Range", func(r *ole.IDispatch) error {
					return with(r, "Font", func(f *ole.IDispatch) error { return put(f, "Bold", true) })
				}, a); err != nil {
					return err
				}
			}
			if err := fillRange(ws, addr(head, c, head, c+4), headerFill); err != nil {
				return err
			}
			if err := fillRange(ws, addr(head, c+7, head, c+7), targetFill); err != nil {
				return err
			}
			return rangePut(ws, addr(head, c, head, c+7), "ColumnWidth", 12)
		}},
		{"서식", func() error { // 열 전체에 걸어야 비어 있는 칸까지 쓰인 범위로 잡히지 않는다
			return rangePut(ws, colName(c)+":"+colName(c), "NumberFormat", statsDateFmt)
		}},
		{"함수", func() error {
			count := statsRows(rows)
			grid := statsFormulas(h.cols[colDate], h.cols[colTime], c, first, last, count, targetCell)
			return putFormula(ws, addr(first, c, first+count-1, c+4), grid)
		}},
		{"부족 표시", func() error { // 부족한 날은 빨간 글자로만 보여 준다. 열 전체의 첫 칸(1행) 기준으로 쓴 식이다
			col := colName(c + 3)
			return with(ws, "Range", func(r *ole.IDispatch) error {
				return with(r, "FormatConditions", func(fc *ole.IDispatch) error {
					cond, err := getDisp(fc, "Add", xlExpression, 1, fmt.Sprintf("=AND(ISNUMBER(%s1),%s1>0)", col, col))
					if err != nil {
						return err
					}
					defer cond.Release()
					return with(cond, "Font", func(f *ole.IDispatch) error { return put(f, "Color", redFont) })
				})
			}, col+":"+col)
		}},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			warns = append(warns, fmt.Sprintf("날짜별 통계의 %s을(를) 쓰지 못했습니다%s. 엑셀 2019 이상이 필요합니다. 결과 파일에서 직접 만드세요", s.name, comCode(err)))
			if s.name == "함수" {
				break
			}
		}
	}
	calcSheet(ws)
	if txt := rangeText(ws, addr(first, c, first, c)); strings.HasPrefix(txt, "#") {
		warns = append(warns, "날짜별 통계를 계산하지 못했습니다("+txt+"). 통계 자리에 다른 내용이 있는지 확인하세요")
	}
	return warns
}

func rangeText(ws *ole.IDispatch, a string) (s string) {
	with(ws, "Range", func(r *ole.IDispatch) error { s = getStr(r, "Text"); return nil }, a)
	return s
}
