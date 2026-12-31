package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	ole "github.com/go-ole/go-ole"
)

// OutRow 는 결과 엑셀에 쓸 한 행이다.
type OutRow struct {
	Date   string `json:"date"`
	Infra  string `json:"infra"` // 비우면 OO
	Gubun  string `json:"gubun"`
	Detail string `json:"detail"`
	Work   string `json:"work"`
	User   string `json:"user"`
	Dept   string `json:"dept"`
	No     string `json:"no"`
	Unsure bool   `json:"unsure"`
	Time   string `json:"time"`   // 처리시간. 빈 글, 분(숫자 글), 또는 = 로 시작하는 함수(첫 행 기준, 행마다 번호를 바꿔 쓴다)
	Manual bool   `json:"manual"` // 인시던트가 아닌 업무로 직접 더한 행
	Raw    bool   `json:"raw"`    // 붙여넣거나 첨부한 행. 빈 칸을 채우지 않는다
}

// blank 는 붙여넣은 빈 줄인지 본다. 빈 줄은 노랗게 칠하지도 않는다.
func (o OutRow) blank() bool {
	return o.Raw && strings.TrimSpace(o.Date+o.Infra+o.Gubun+o.Detail+o.Work+o.Time+o.User+o.Dept+o.No) == ""
}

// RefSheet 는 기준표가 든 시트의 값이다. 시간 함수가 기준표를 참조할 때 결과 파일에 같은 이름·같은 위치로 넣는다.
// Top, Left 는 1부터 센 시트의 첫 칸이다. 수식과 서식은 담지 않는다.
type RefSheet struct {
	Name  string     `json:"name"`
	Top   int        `json:"top"`
	Left  int        `json:"left"`
	Cells [][]string `json:"cells"`
	Cut   bool       `json:"cut,omitempty"` // 한도(5,000행, 30열)를 넘어 뒷부분을 뺌
}

const (
	maxRefSheetRows = 5000
	maxRefSheetCols = 30
)

const needCheck = "확인 필요"

const (
	colDate   = "날짜"
	colInfra  = "인프라구분"
	colGubun  = "구분"
	colDetail = "세부내용"
	colWork   = "작업내용"
	colTime   = "처리시간"
	colUser   = "요청자"
	colDept   = "부서"
	colNo     = "구분(인시던트)"

	headerScanRows = 20
	minHeaderCells = 7   // 제목 줄에서 A~I 중 채워져 있어야 하는 칸 수
	belowScanRows  = 200 // 제목 아래에서 날짜를 찾는 행 수
	readChunk      = 5000
	yellow         = 0xA8F1FF // #FFF1A8 (엑셀은 BGR 순서)

	xlSheetVisible    = -1
	xlNone            = -4142
	xlWBATWorksheet   = -4167
	xlOpenXMLWorkbook = 51
)

var (
	histColumns = []string{colDate, colInfra, colGubun, colDetail, colWork, colTime, colUser, colDept, colNo}
	refColumns  = []string{colGubun, colDetail, colWork, colTime} // 기준표 A~D
)

// ---------- 엑셀 없이 시험할 수 있는 함수 ----------

// normHeader 는 제목의 공백과 줄바꿈을 지우고 전각 괄호를 바꾼다.
func normHeader(s string) string {
	s = strings.NewReplacer("（", "(", "）", ")").Replace(s)
	return strings.Join(strings.Fields(s), "")
}

// cellAt 은 줄이 짧아도 안전하게 칸 값을 돌려준다.
func cellAt(line []string, i int) string {
	if i < len(line) {
		return line[i]
	}
	return ""
}

var (
	dateNumRe = regexp.MustCompile(`^(?:\d{2,4}\s*[-./]\s*)?\d{1,2}\s*[-./]\s*\d{1,2}\.?(?:$|[\sT(（]|[월화수목금토일])`)
	dateKorRe = regexp.MustCompile(`^(?:\d{2,4}\s*년\s*)?\d{1,2}\s*월\s*\d{1,2}\s*일`)
)

// isDateLike 는 날짜처럼 보이는 값인지 본다. 엑셀 날짜는 Value2 로 읽으면 46000 같은 숫자다.
// 1, 2, 3 같은 일련번호는 날짜가 아니다. 그래야 맨 앞에 번호 열이 있는 표를 한 칸 밀려 읽지 않는다.
func isDateLike(s string) bool {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseFloat(s, 64); err == nil {
		return n >= 30000 && n < 80000 // 1982년 ~ 2119년
	}
	return dateNumRe.MatchString(s) || dateKorRe.MatchString(s)
}

// findHeader 는 과거 업무량의 제목 행(0부터)을 찾는다. 제목 이름은 보지 않는다.
// 처음 20행 중 A~I 가 minHeaderCells 칸 이상 차 있고 A 가 비지 않았으며 날짜가 아닌 첫 행이다. 없으면 -1.
func findHeader(grid [][]string) int {
	for r, line := range grid[:min(len(grid), headerScanRows)] {
		filled := 0
		for i := range histColumns {
			if strings.TrimSpace(cellAt(line, i)) != "" {
				filled++
			}
		}
		if a := strings.TrimSpace(cellAt(line, 0)); filled >= minHeaderCells && a != "" && !isDateLike(a) {
			return r
		}
	}
	return -1
}

// worklogBelow 는 제목 아래 칸으로 업무량 시트인지 가린다. 자료가 없거나 A 에 날짜가 있으면 업무량 시트다.
// 날짜 없이 자료만 있으면(통계 시트 등) 아니다.
func worklogBelow(below [][]string) (ok, hasData bool) {
	hasDate := false
	for _, line := range below {
		for i := range histColumns {
			if strings.TrimSpace(cellAt(line, i)) != "" {
				hasData = true
			}
		}
		if isDateLike(cellAt(line, 0)) {
			hasDate = true
		}
	}
	return !hasData || hasDate, hasData
}

// sameHeader 는 줄이 제목(head 는 normHeader 를 거친 값)과 칸마다 같은지 본다. 반복된 제목 줄을 알아보는 데 쓴다.
func sameHeader(line, head []string) bool {
	for i, h := range head {
		if normHeader(cellAt(line, i)) != h {
			return false
		}
	}
	return true
}

func headerError(path string) error {
	return fmt.Errorf("%q 파일에서 업무량 표를 찾지 못했습니다. A~I열이 날짜, 인프라구분, 구분, 세부내용, 작업내용, 처리시간, 요청자, 부서, 인시던트 번호 순서인지, 처음 %d행 안에 제목 줄이 있는지 확인하세요. 제목 이름은 달라도 됩니다",
		filepath.Base(path), headerScanRows)
}

func timesError(path string) error {
	return fmt.Errorf("%q 파일에서 시간 데이터를 찾지 못했습니다. A열에 세부내용, B열에 시간(분)이 있는지 확인하세요", filepath.Base(path))
}

func refError(path string) error {
	return fmt.Errorf("%q 파일에서 기준표를 찾지 못했습니다. A열 구분, B열 세부내용, C열 작업내용 순서인지 확인하세요. 제목 이름은 달라도 됩니다", filepath.Base(path))
}

// refRows 는 A~C 값을 기준표 행으로 바꾼다. D 는 RefTimeCell 을 거친 처리시간이고 없어도 된다. 제목은 이름이 아니라 위치로 정한다.
// 처음 20행에서 A, B, C 가 모두 찬 첫 줄이 제목이다. 그 줄의 C 에 칸(OO 등)이 있으면 제목이 없는 표이고 그 줄이 첫 자료다.
func refRows(grid [][]string) []RefRow {
	start, head := len(grid), []string(nil)
	for r, line := range grid[:min(len(grid), headerScanRows)] {
		a, b, c := strings.TrimSpace(cellAt(line, 0)), strings.TrimSpace(cellAt(line, 1)), strings.TrimSpace(cellAt(line, 2))
		if a == "" || b == "" || c == "" {
			continue
		}
		if _, slots := SplitTemplate(c); len(slots) > 0 {
			start = r
		} else {
			start, head = r+1, []string{normHeader(a), normHeader(b), normHeader(c)}
		}
		break
	}
	var out []RefRow
	seen := map[refKey]int{} // 같은 행이 또 나오면 처음 것을 두되, 처리시간이 비어 있으면 뒤의 값을 쓴다
	gubun, detail := "", ""
	for _, line := range grid[start:] {
		a, b, c := strings.TrimSpace(cellAt(line, 0)), strings.TrimSpace(cellAt(line, 1)), strings.TrimSpace(cellAt(line, 2))
		if head != nil && sameHeader(line, head) { // 중간에 반복된 제목
			continue
		}
		if a != "" {
			gubun, detail = a, ""
		}
		if b == "" && c == "" {
			continue
		}
		if b != "" {
			detail = b
		}
		row := RefRow{Gubun: gubun, Detail: detail, Template: c, Time: strings.TrimSpace(cellAt(line, 3))} // 빈 세부내용은 같은 구분 안의 위 값을 쓴다
		if i, ok := seen[row.Key()]; !ok {
			seen[row.Key()] = len(out)
			out = append(out, row)
		} else if out[i].Time == "" {
			out[i].Time = row.Time
		}
	}
	return out
}

var fmtLiteral = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.|_.|\*.`)

// isDateFormat 은 표시 형식에 연도나 일이 있는지 본다.
func isDateFormat(f string) bool {
	return strings.ContainsAny(strings.ToLower(fmtLiteral.ReplaceAllString(f, "")), "yd")
}

// dateSerial 은 YYYY-MM-DD 를 엑셀 날짜 값으로 바꾼다.
func dateSerial(s string, base1904 bool) (float64, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil || t.Year() < 1905 {
		return 0, false
	}
	days := t.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24
	if base1904 {
		days -= 1462
	}
	return days, true
}

// needsYellow 는 사용자가 확인하거나 채워야 하는 값인지 본다.
func needsYellow(v string) bool {
	_, slots := SplitTemplate(v)
	return len(slots) > 0 || strings.Contains(v, needCheck)
}

// outputPath 는 아직 없는 결과 파일 이름을 정한다.
func outputPath(dir string, now time.Time) string {
	base := filepath.Join(dir, "업무량_"+now.Format("20060102_150405"))
	p := base + ".xlsx"
	for i := 2; i < 1000; i++ {
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = fmt.Sprintf("%s_%d.xlsx", base, i)
	}
	return ""
}

func colName(c int) string {
	s := ""
	for ; c > 0; c = (c - 1) / 26 {
		s = string(rune('A'+(c-1)%26)) + s
	}
	return s
}

// addr 는 1부터 세는 행과 열로 A1 주소를 만든다.
func addr(r1, c1, r2, c2 int) string {
	return fmt.Sprintf("%s%d:%s%d", colName(c1), r1, colName(c2), r2)
}

func rowsAddr(r1, r2 int) string { return fmt.Sprintf("%d:%d", r1, r2) }

// ---------- 읽기 ----------

func checkFile(path string) (string, error) {
	name := filepath.Base(path)
	abs, err := filepath.Abs(path) // 엑셀의 작업 폴더는 이 프로그램과 다르다
	if err != nil {
		return "", fmt.Errorf("%q 파일 위치를 알 수 없습니다. 파일을 다시 고르세요", name)
	}
	if st, err := os.Stat(abs); err != nil || st.IsDir() {
		return "", fmt.Errorf("%q 파일을 찾을 수 없습니다. 파일을 다시 고르세요", name)
	}
	return abs, nil
}

// openError 는 엑셀이 파일을 열지 못한 오류다. cause 는 엑셀이 준 것으로 폴더 경로가 있을 수 있다.
type openError struct {
	msg   string
	cause error
}

func (e *openError) Error() string { return e.msg }

// withSource 는 사용자 파일을 읽기 전용으로 열고, 저장하지 않고 닫는다.
func withSource(books *ole.IDispatch, path string, fn func(wb *ole.IDispatch) error) error {
	// 가짜 암호를 주면 암호가 걸린 파일에서 숨은 암호 창 대신 오류가 난다. 다른 파일에서는 무시된다.
	wb, err := getDisp(books, "Open", path, 0, true, 5, "-")
	if err != nil {
		return &openError{fmt.Sprintf("%q 파일을 열 수 없습니다. 엑셀에서 열리는지, 암호가 걸려 있는지 확인하세요%s", filepath.Base(path), comCode(err)), err}
	}
	defer wb.Release()
	defer call(wb, "Close", false)
	return fn(wb)
}

// usedEnd 는 시트에서 쓰인 마지막 행과 열이다.
func usedEnd(ws *ole.IDispatch) (rows, cols int, err error) {
	err = with(ws, "UsedRange", func(u *ole.IDispatch) error {
		rows, cols = int(getNum(u, "Row"))-1, int(getNum(u, "Column"))-1
		if err := with(u, "Rows", func(d *ole.IDispatch) error { rows += int(getNum(d, "Count")); return nil }); err != nil {
			return err
		}
		return with(u, "Columns", func(d *ole.IDispatch) error { cols += int(getNum(d, "Count")); return nil })
	})
	return rows, cols, err
}

// header 는 찾은 제목이다. 행과 열은 1부터 센다. bottom 은 세로로 병합된 제목의 끝 행이다.
// text 는 제목 줄 각 칸의 normHeader 값이고, hasData 는 제목 아래에 자료가 있는지다.
type header struct {
	bottom, lastRow int
	cols            map[string]int
	text            []string
	hasData         bool
}

func (h *header) span() (lo, hi int) {
	lo = 1 << 30
	for _, c := range h.cols {
		lo, hi = min(lo, c), max(hi, c)
	}
	return lo, hi
}

// sheetHeader 는 시트의 처음 20행에서 제목을 찾는다. 열은 A~I 로 정해져 있다. 제목이 없거나 업무량 시트가 아니면 h 는 nil.
func sheetHeader(ws *ole.IDispatch) (h *header, err error) {
	rows, _, err := usedEnd(ws)
	if err != nil {
		return nil, err
	}
	grid, err := readBlock(ws, "Value2", addr(1, 1, min(rows, headerScanRows), len(histColumns)))
	if err != nil {
		return nil, err
	}
	r := findHeader(grid)
	if r < 0 {
		return nil, nil
	}
	var below [][]string
	if first := r + 2; first <= rows { // 날짜는 제목 바로 아래 일부만 본다
		if below, err = readBlock(ws, "Value2", addr(first, 1, min(rows, r+1+belowScanRows), len(histColumns))); err != nil {
			return nil, err
		}
	}
	ok, hasData := worklogBelow(below)
	if !ok {
		return nil, nil
	}
	h = &header{lastRow: rows, hasData: hasData, cols: map[string]int{}}
	for i, n := range histColumns {
		h.cols[n] = i + 1
		h.text = append(h.text, normHeader(cellAt(grid[r], i)))
		high, err := mergedRows(ws, r+1, i+1)
		if err != nil {
			return nil, err
		}
		h.bottom = max(h.bottom, r+high)
	}
	return h, nil
}

// mergedRows 는 셀이 든 병합 영역의 행 수다. 병합이 없으면 1.
func mergedRows(ws *ole.IDispatch, r, c int) (n int, err error) {
	err = with(ws, "Range", func(cell *ole.IDispatch) error {
		return with(cell, "MergeArea", func(m *ole.IDispatch) error {
			return with(m, "Rows", func(rs *ole.IDispatch) error { n = int(getNum(rs, "Count")); return nil })
		})
	}, addr(r, c, r, c))
	return n, err
}

// eachHeader 는 업무량 표가 있는 시트마다 fn 을 부른다. fn 이 false 를 주면 멈춘다.
func eachHeader(wb *ole.IDispatch, path string, fn func(ws *ole.IDispatch, h *header) (more bool, err error)) error {
	return with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
		found := false
		for i, n := 1, int(getNum(sheets, "Count")); i <= n; i++ {
			more := true
			err := with(sheets, "Item", func(ws *ole.IDispatch) error {
				h, err := sheetHeader(ws)
				if err != nil || h == nil {
					return err
				}
				found = true
				more, err = fn(ws, h)
				return err
			}, i)
			if err != nil {
				return err
			}
			if !more {
				return nil
			}
		}
		if !found {
			return headerError(path)
		}
		return nil
	})
}

// eachChunk 는 제목 아래 자료를 나누어 읽는다. first 는 grid 첫 행의 시트 행 번호다.
func eachChunk(ws *ole.IDispatch, h *header, fn func(first int, grid [][]string)) error {
	lo, hi := h.span()
	for r := h.bottom + 1; r <= h.lastRow; r += readChunk {
		grid, err := readBlock(ws, "Value2", addr(r, lo, min(r+readChunk-1, h.lastRow), hi))
		if err != nil {
			return err
		}
		fn(r, grid)
	}
	return nil
}

func readError(path string, err error) error {
	var oe *ole.OleError
	if errors.As(err, &oe) {
		return fmt.Errorf("%q 파일을 읽지 못했습니다. 엑셀에서 열리는지 확인한 뒤 다시 시도하세요%s", filepath.Base(path), comCode(err))
	}
	return err
}

// ReadReference 는 기준표(A 구분, B 세부내용, C 작업내용, D 처리시간)를 읽는다. 열 위치로 정하고 제목 이름은 보지 않는다.
// 칸(OO 등)이 있는 작업내용이 든 첫 시트를 쓰고, 없으면 기준표 행이 나온 첫 시트를 쓴다.
// D 는 없어도 된다. 있으면 RefTimeCell 로 분이나 함수를 정한다. 기준표 시트의 값도 함께 돌려준다.
func ReadReference(path string) ([]RefRow, RefSheet, error) {
	abs, err := checkFile(path)
	if err != nil {
		return nil, RefSheet{}, err
	}
	var out []RefRow
	var sheet RefSheet
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, abs, func(wb *ole.IDispatch) error {
			return with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
				var first []RefRow
				firstAt, outAt := 0, 0
				n := int(getNum(sheets, "Count"))
				// 블록 모양 시트가 있으면 앞에 다른 시트가 있어도 그 시트를 쓴다
				for i := 1; i <= n && out == nil; i++ {
					err := with(sheets, "Item", func(ws *ole.IDispatch) error {
						block, ok, err := readBlockSheet(ws)
						if ok && err == nil {
							out, outAt = block, i
						}
						return err
					}, i)
					if err != nil {
						return err
					}
				}
				for i := 1; i <= n && out == nil; i++ {
					err := with(sheets, "Item", func(ws *ole.IDispatch) error {
						got, err := readRefSheetRows(ws)
						if err != nil {
							return err
						}
						if first == nil {
							first, firstAt = got, i
						}
						if slices.ContainsFunc(got, func(r RefRow) bool { _, slots := SplitTemplate(r.Template); return len(slots) > 0 }) {
							out, outAt = got, i
						}
						return nil
					}, i)
					if err != nil {
						return err
					}
				}
				if out == nil {
					out, outAt = first, firstAt
				}
				if len(out) == 0 {
					return nil
				}
				return with(sheets, "Item", func(ws *ole.IDispatch) (err error) {
					sheet, err = snapshotSheet(ws)
					return err
				}, outAt)
			})
		})
	})
	if err != nil {
		return nil, RefSheet{}, readError(abs, err)
	}
	if len(out) == 0 {
		return nil, RefSheet{}, refError(abs)
	}
	return out, sheet, nil
}

// readBlockSheet 는 블록 모양 기준표 시트를 읽는다. 그 모양이 아니면 ok 가 거짓이다.
func readBlockSheet(ws *ole.IDispatch) (out []RefRow, ok bool, err error) {
	rows, cols, err := usedEnd(ws)
	if err != nil || rows < 3 {
		return nil, false, err
	}
	grid, err := readBlock(ws, "Value2", addr(1, 1, min(rows, maxBlockRows), min(max(cols, 1), maxBlockCols)))
	if err != nil {
		return nil, false, err
	}
	return blockRefs(grid)
}

// readRefSheetRows 는 시트 한 장의 기준표 행을 읽는다. D 열에 수식이 있을 때만 수식 글을 따로 읽는다.
func readRefSheetRows(ws *ole.IDispatch) ([]RefRow, error) {
	rows, _, err := usedEnd(ws)
	if err != nil {
		return nil, err
	}
	h := &header{lastRow: rows, cols: map[string]int{}}
	for j, c := range refColumns {
		h.cols[c] = j + 1
	}
	const timeCol = 4
	hasFormula := false
	if rows > 0 {
		err = with(ws, "Range", func(r *ole.IDispatch) error {
			b, ok := getVal(r, "HasFormula").(bool)
			hasFormula = b || !ok // 일부만 수식이면 값이 비어 있다
			return nil
		}, addr(1, timeCol, rows, timeCol))
		if err != nil {
			return nil, err
		}
	}
	var grid [][]string
	var readErr error
	err = eachChunk(ws, h, func(top int, g [][]string) {
		if hasFormula && readErr == nil {
			var f [][]string
			if f, readErr = readBlock(ws, "Formula", addr(top, timeCol, top+len(g)-1, timeCol)); readErr == nil {
				for r := range g {
					g[r][timeCol-1] = RefTimeCell(cellAt(f[r], 0), g[r][timeCol-1])
				}
			}
		} else if !hasFormula {
			for r := range g {
				g[r][timeCol-1] = RefTimeCell("", g[r][timeCol-1])
			}
		}
		grid = append(grid, g...)
	})
	if err = errors.Join(err, readErr); err != nil {
		return nil, err
	}
	return refRows(grid), nil
}

// snapshotSheet 는 시트의 사용 범위 값을 읽는다. 한도를 넘으면 앞부분만 읽고 Cut 을 켠다.
func snapshotSheet(ws *ole.IDispatch) (RefSheet, error) {
	sh := RefSheet{Name: getStr(ws, "Name"), Top: 1, Left: 1}
	rows, cols, err := usedEnd(ws)
	if err != nil {
		return sh, err
	}
	err = with(ws, "UsedRange", func(u *ole.IDispatch) error {
		sh.Top, sh.Left = int(getNum(u, "Row")), int(getNum(u, "Column"))
		return nil
	})
	if err != nil {
		return sh, err
	}
	nr, nc := rows-sh.Top+1, cols-sh.Left+1
	if nr > maxRefSheetRows || nc > maxRefSheetCols {
		sh.Cut = true
		nr, nc = min(nr, maxRefSheetRows), min(nc, maxRefSheetCols)
	}
	if nr < 1 || nc < 1 {
		sh.Cells = [][]string{}
		return sh, nil
	}
	sh.Cells, err = readBlock(ws, "Value2", addr(sh.Top, sh.Left, sh.Top+nr-1, sh.Left+nc-1))
	return sh, err
}

// ReadHistory 는 과거 업무량을 읽는다. 월별로 나뉜 파일을 위해 업무량 표가 있는 시트를 모두 읽는다.
func ReadHistory(path string) ([]HistRow, error) {
	abs, err := checkFile(path)
	if err != nil {
		return nil, err
	}
	out := []HistRow{}
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, abs, func(wb *ole.IDispatch) error {
			return eachHeader(wb, abs, func(ws *ole.IDispatch, h *header) (bool, error) {
				lo, _ := h.span()
				return true, eachChunk(ws, h, func(_ int, grid [][]string) {
					for _, line := range grid {
						get := func(n string) string { return strings.TrimSpace(line[h.cols[n]-lo]) }
						row := HistRow{Gubun: get(colGubun), Detail: get(colDetail), Work: get(colWork), No: get(colNo)}
						if row != (HistRow{}) && !sameHeader(line, h.text) { // 빈 행과 반복된 제목은 뺀다
							row.Infra, row.User, row.Dept = get(colInfra), get(colUser), get(colDept)
							row.Minutes, _ = ParseMinutes(get(colTime))
							out = append(out, row)
						}
					}
				})
			})
		})
	})
	if err != nil {
		return nil, readError(abs, err)
	}
	return out, nil
}
