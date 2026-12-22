package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	ole "github.com/go-ole/go-ole"
)

// OutRow 는 결과 엑셀에 쓸 한 행이다.
type OutRow struct {
	Date   string `json:"date"`
	Gubun  string `json:"gubun"`
	Detail string `json:"detail"`
	Work   string `json:"work"`
	User   string `json:"user"`
	Dept   string `json:"dept"`
	No     string `json:"no"`
	Unsure bool   `json:"unsure"`
}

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
	readChunk      = 5000
	yellow         = 0xA8F1FF // #FFF1A8 (엑셀은 BGR 순서)

	xlSheetVisible    = -1
	xlNone            = -4142
	xlWBATWorksheet   = -4167
	xlOpenXMLWorkbook = 51
)

var (
	histColumns = []string{colDate, colInfra, colGubun, colDetail, colWork, colTime, colUser, colDept, colNo}
	refColumns  = []string{colGubun, colDetail, colWork}
)

// ---------- 엑셀 없이 시험할 수 있는 함수 ----------

// normHeader 는 제목의 공백과 줄바꿈을 지우고 전각 괄호를 바꾼다.
func normHeader(s string) string {
	s = strings.NewReplacer("（", "(", "）", ")").Replace(s)
	return strings.Join(strings.Fields(s), "")
}

// findHeader 는 names 가 모두 있는 행(0부터)과 열 위치를 찾는다.
// 없으면 row 는 -1, missing 은 가장 비슷한 행에 없는 열이다.
func findHeader(grid [][]string, names []string) (row int, cols map[string]int, missing []string) {
	missing = names
	for r, line := range grid {
		found := map[string]int{}
		for c, v := range line {
			n := normHeader(v)
			if _, dup := found[n]; !dup && slices.Contains(names, n) {
				found[n] = c
			}
		}
		if len(found) == len(names) {
			return r, found, nil
		}
		if len(names)-len(found) < len(missing) {
			missing = nil
			for _, n := range names {
				if _, ok := found[n]; !ok {
					missing = append(missing, n)
				}
			}
		}
	}
	return -1, nil, missing
}

func headerError(path string, missing []string) error {
	return fmt.Errorf("%q 파일에서 제목 행을 찾지 못했습니다. 없는 열: %s. 처음 %d행 안에 이 제목이 있는지 확인하거나 다른 파일을 고르세요",
		filepath.Base(path), strings.Join(missing, ", "), headerScanRows)
}

// refRows 는 제목 아래의 A~C 값을 기준표 행으로 바꾼다.
func refRows(grid [][]string) []RefRow {
	var out []RefRow
	seen := map[RefRow]bool{}
	gubun, detail := "", ""
	for _, line := range grid {
		a, b, c := strings.TrimSpace(line[0]), strings.TrimSpace(line[1]), strings.TrimSpace(line[2])
		if normHeader(a) == colGubun && normHeader(b) == colDetail { // 중간에 반복된 제목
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
		row := RefRow{Gubun: gubun, Detail: detail, Template: c} // 빈 세부내용은 같은 구분 안의 위 값을 쓴다
		if !seen[row] {
			seen[row] = true
			out = append(out, row)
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

// withSource 는 사용자 파일을 읽기 전용으로 열고, 저장하지 않고 닫는다.
func withSource(books *ole.IDispatch, path string, fn func(wb *ole.IDispatch) error) error {
	// 가짜 암호를 주면 암호가 걸린 파일에서 숨은 암호 창 대신 오류가 난다. 다른 파일에서는 무시된다.
	wb, err := getDisp(books, "Open", path, 0, true, 5, "-")
	if err != nil {
		return fmt.Errorf("%q 파일을 열 수 없습니다. 엑셀에서 열리는지, 암호가 걸려 있는지 확인하세요%s", filepath.Base(path), comCode(err))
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
type header struct {
	bottom, lastRow int
	cols            map[string]int
}

func (h *header) span() (lo, hi int) {
	lo = 1 << 30
	for _, c := range h.cols {
		lo, hi = min(lo, c), max(hi, c)
	}
	return lo, hi
}

// sheetHeader 는 시트의 처음 20행에서 제목을 찾는다. 없으면 h 는 nil.
func sheetHeader(ws *ole.IDispatch, names []string) (h *header, missing []string, err error) {
	rows, cols, err := usedEnd(ws)
	if err != nil {
		return nil, nil, err
	}
	grid, err := readBlock(ws, "Value2", addr(1, 1, min(rows, headerScanRows), cols))
	if err != nil {
		return nil, nil, err
	}
	r, found, missing := findHeader(grid, names)
	if r < 0 {
		return nil, missing, nil
	}
	h = &header{lastRow: rows, cols: map[string]int{}}
	for n, c := range found {
		h.cols[n] = c + 1
		high, err := mergedRows(ws, r+1, c+1)
		if err != nil {
			return nil, nil, err
		}
		h.bottom = max(h.bottom, r+high)
	}
	return h, nil, nil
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

// eachHeader 는 제목이 있는 시트마다 fn 을 부른다. fn 이 false 를 주면 멈춘다.
func eachHeader(wb *ole.IDispatch, path string, names []string, fn func(ws *ole.IDispatch, h *header) (more bool, err error)) error {
	return with(wb, "Worksheets", func(sheets *ole.IDispatch) error {
		missing, found := names, false
		for i, n := 1, int(getNum(sheets, "Count")); i <= n; i++ {
			more := true
			err := with(sheets, "Item", func(ws *ole.IDispatch) error {
				h, miss, err := sheetHeader(ws, names)
				if err != nil {
					return err
				}
				if h == nil {
					if len(miss) < len(missing) {
						missing = miss
					}
					return nil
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
			return headerError(path, missing)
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

// ReadReference 는 기준표(A 구분, B 세부내용, C 작업내용)를 읽는다. 제목이 있는 첫 시트를 쓴다.
func ReadReference(path string) ([]RefRow, error) {
	abs, err := checkFile(path)
	if err != nil {
		return nil, err
	}
	var out []RefRow
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, abs, func(wb *ole.IDispatch) error {
			return eachHeader(wb, abs, refColumns, func(ws *ole.IDispatch, h *header) (bool, error) {
				for i, n := range refColumns {
					if h.cols[n] != i+1 {
						return false, fmt.Errorf("%q 파일의 열 순서가 다릅니다. A열 구분, B열 세부내용, C열 작업내용 순서인 기준표를 고르세요", filepath.Base(abs))
					}
				}
				var grid [][]string
				err := eachChunk(ws, h, func(_ int, g [][]string) { grid = append(grid, g...) })
				out = refRows(grid)
				return false, err
			})
		})
	})
	if err != nil {
		return nil, readError(abs, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%q 파일에 기준표 내용이 없습니다. 제목 아래에 행이 있는지 확인하세요", filepath.Base(abs))
	}
	return out, nil
}

// ReadHistory 는 과거 업무량을 읽는다. 월별로 나뉜 파일을 위해 제목이 있는 시트를 모두 읽는다.
func ReadHistory(path string) ([]HistRow, error) {
	abs, err := checkFile(path)
	if err != nil {
		return nil, err
	}
	out := []HistRow{}
	err = withExcel(func(_, books *ole.IDispatch) error {
		return withSource(books, abs, func(wb *ole.IDispatch) error {
			return eachHeader(wb, abs, histColumns, func(ws *ole.IDispatch, h *header) (bool, error) {
				lo, _ := h.span()
				return true, eachChunk(ws, h, func(_ int, grid [][]string) {
					for _, line := range grid {
						get := func(n string) string { return strings.TrimSpace(line[h.cols[n]-lo]) }
						row := HistRow{Gubun: get(colGubun), Detail: get(colDetail), Work: get(colWork), No: get(colNo)}
						if row != (HistRow{}) && normHeader(row.No) != colNo { // 빈 행과 반복된 제목은 뺀다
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
