package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// WriteOptions 는 결과 파일에 더 쓸 내용이다.
type WriteOptions struct {
	Target int       // 하루 목표(분). 통계의 목표 칸에 들어간다
	Ref    *RefSheet // 시간 함수가 참조할 기준표 시트. 없으면 기준표를 참조하는 함수는 쓰지 못한다
}

// WriteReport 는 만든 파일과, 만들면서 알릴 일(비워 둔 처리시간 등)이다. 경고는 사용자에게 그대로 보인다.
type WriteReport struct {
	Path     string
	Warnings []string
}

// WriteResult 는 새 행만 든 새 엑셀 파일을 만들고 그 경로를 돌려준다.
// 과거 업무량이 있으면 제목과 서식을 그대로 가져온다.
// 처리시간 함수나 통계를 쓰지 못해도 파일은 만들고, 그 사실을 Warnings 로 알린다.
func WriteResult(histPath, outDir string, rows []OutRow, opt WriteOptions, now time.Time) (WriteReport, error) {
	if len(rows) == 0 {
		return WriteReport{}, errors.New("엑셀로 만들 행이 없습니다. 날짜와 인시던트번호 목록을 먼저 넣으세요")
	}
	dir, err := filepath.Abs(outDir)
	if err != nil {
		return WriteReport{}, errors.New("결과 폴더 위치를 알 수 없습니다. 프로그램을 다른 폴더로 옮겨 다시 실행하세요")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return WriteReport{}, errors.New("결과 폴더를 찾을 수 없습니다. 폴더가 있는지 확인하세요")
	}
	out := ""
	var warns []string
	finish := func(wb, ws *ole.IDispatch, h *header, dataRow int) error {
		if err := writeRows(wb, ws, h, dataRow, rows); err != nil {
			return err
		}
		if err := cleanBook(wb, ws, h.bottom); err != nil {
			return err
		}
		warns = append(warns, writeTimes(wb, ws, h, rows, opt.Ref)...)
		warns = append(warns, writeStats(ws, h, len(rows), opt.Target)...)
		showTop(wb, ws)
		if out = outputPath(dir, now); out == "" {
			return errors.New("결과 파일 이름을 정하지 못했습니다. 결과 폴더에 쓸 수 있는지 확인하세요")
		}
		if err := call(wb, "SaveAs", out, xlOpenXMLWorkbook); err != nil {
			return fmt.Errorf("%q 파일을 저장할 수 없습니다. 결과 폴더의 쓰기 권한과 남은 공간을 확인하세요%s", filepath.Base(out), comCode(err))
		}
		return nil
	}

	if strings.TrimSpace(histPath) == "" {
		err = withExcel(func(_, books *ole.IDispatch) error {
			wb, err := getDisp(books, "Add", xlWBATWorksheet)
			if err != nil {
				return err
			}
			defer wb.Release()
			defer call(wb, "Close", false)
			return with(wb, "ActiveSheet", func(ws *ole.IDispatch) error {
				h, err := plainHeader(ws)
				if err != nil {
					return err
				}
				return finish(wb, ws, h, 0)
			})
		})
	} else {
		abs, e := checkFile(histPath)
		if e != nil {
			return WriteReport{}, e
		}
		err = withExcel(func(app, books *ole.IDispatch) error {
			return withSource(books, abs, func(src *ole.IDispatch) error { return copySheet(app, src, abs, finish) })
		})
	}
	if err != nil {
		var oe *ole.OleError
		if errors.As(err, &oe) {
			err = fmt.Errorf("결과 엑셀을 만들지 못했습니다. 다시 시도하고, 계속되면 과거 업무량 파일이 엑셀에서 정상인지 확인하세요%s", comCode(err))
		}
		return WriteReport{}, err
	}
	return WriteReport{Path: out, Warnings: warns}, nil
}

// plainHeader 는 과거 파일이 없을 때 기본 제목을 만든다.
func plainHeader(ws *ole.IDispatch) (*header, error) {
	h := &header{bottom: 1, lastRow: 1, cols: map[string]int{}}
	widths := []float64{12, 12, 18, 22, 50, 10, 12, 16, 18}
	for i, n := range histColumns {
		h.cols[n] = i + 1
		cell := addr(1, i+1, 1, i+1)
		if err := rangePut(ws, cell, "Value2", n); err != nil {
			return nil, err
		}
		if err := rangePut(ws, cell, "ColumnWidth", widths[i]); err != nil {
			return nil, err
		}
	}
	return h, with(ws, "Range", func(r *ole.IDispatch) error {
		return with(r, "Font", func(f *ole.IDispatch) error { return put(f, "Bold", true) })
	}, addr(1, 1, 1, len(histColumns)))
}

// copySheet 는 제목이 있는 시트를 새 통합 문서로 복사하고 과거 자료를 지운 뒤 finish 를 부른다.
func copySheet(app, src *ole.IDispatch, path string, finish func(wb, ws *ole.IDispatch, h *header, dataRow int) error) error {
	// 자료가 있는 시트를 먼저, 같으면 보이는 시트를 먼저 고른다. 그래도 같으면 앞의 시트다.
	index, rank := 0, -1
	err := eachHeader(src, path, func(ws *ole.IDispatch, h *header) (bool, error) {
		visible := getNum(ws, "Visible") == xlSheetVisible
		r := 0
		if h.hasData {
			r += 2
		}
		if visible {
			r++
		}
		if r > rank {
			index, rank = int(getNum(ws, "Index")), r
		}
		return r < 3, nil // 자료가 있는 보이는 시트보다 나은 시트는 없다
	})
	if err != nil {
		return err
	}
	visible := rank&1 == 1
	// Index 는 차트 시트도 세므로 Worksheets 가 아니라 Sheets 에서 얻는다.
	err = with(src, "Sheets", func(ws *ole.IDispatch) error {
		if !visible { // 숨긴 시트는 복사되지 않는다. 원본은 저장하지 않으므로 바뀌지 않는다
			if err := put(ws, "Visible", xlSheetVisible); err != nil {
				return err
			}
		}
		return call(ws, "Copy") // 인자가 없으면 새 통합 문서가 생긴다
	}, index)
	if err != nil {
		return fmt.Errorf("%q 파일의 시트를 복사할 수 없습니다. 통합 문서 보호를 해제한 뒤 다시 시도하세요%s", filepath.Base(path), comCode(err))
	}
	wb, err := getDisp(app, "ActiveWorkbook")
	if err != nil {
		return err
	}
	defer wb.Release()
	if strings.EqualFold(getStr(wb, "FullName"), getStr(src, "FullName")) {
		return errors.New("새 통합 문서를 만들지 못했습니다. 다시 시도하세요")
	}
	defer call(wb, "Close", false)

	return with(wb, "ActiveSheet", func(ws *ole.IDispatch) error {
		if getBool(ws, "ProtectContents") {
			call(ws, "Unprotect", "") // 암호 없는 보호만 풀린다
			if getBool(ws, "ProtectContents") {
				return fmt.Errorf("%q 파일의 시트가 암호로 보호되어 있습니다. 시트 보호를 해제한 파일을 고르세요", filepath.Base(path))
			}
		}
		if err := dropFilters(ws); err != nil {
			return err
		}
		h, err := sheetHeader(ws)
		if err != nil {
			return err
		}
		if h == nil {
			return headerError(path)
		}
		dataRow, err := trimData(ws, h)
		if err != nil {
			return err
		}
		return finish(wb, ws, h, dataRow)
	})
}

// dropFilters 는 필터와 표를 없앤다. 필터가 켜져 있으면 숨은 행이 지워지지 않는다.
func dropFilters(ws *ole.IDispatch) error {
	err := with(ws, "ListObjects", func(list *ole.IDispatch) error {
		for i := int(getNum(list, "Count")); i >= 1; i-- {
			err := with(list, "Item", func(lo *ole.IDispatch) error {
				put(lo, "ShowAutoFilter", false)
				return call(lo, "Unlist") // 표 모양은 일반 서식으로 남는다
			}, i)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if getBool(ws, "FilterMode") {
		call(ws, "ShowAllData")
	}
	if getBool(ws, "AutoFilterMode") {
		return put(ws, "AutoFilterMode", false)
	}
	return nil
}

// trimData 는 제목 바로 아래에 과거 자료의 첫 행부터 마지막 행까지만 남긴다.
// 남긴 첫 행 번호를 돌려주고, 자료가 없으면 0 이다. h.lastRow 는 남은 끝 행이 된다.
func trimData(ws *ole.IDispatch, h *header) (int, error) {
	if err := dropShapes(ws, h.bottom); err != nil {
		return 0, err
	}
	first, last := 0, 0
	lo, _ := h.span()
	err := eachChunk(ws, h, func(top int, grid [][]string) {
		for i, line := range grid {
			for _, c := range h.cols {
				if strings.TrimSpace(line[c-lo]) != "" {
					if first == 0 {
						first = top + i
					}
					last = top + i
					break
				}
			}
		}
	})
	if err != nil {
		return 0, err
	}
	err = with(ws, "Range", func(r *ole.IDispatch) error {
		return with(r, "EntireRow", func(e *ole.IDispatch) error { return put(e, "Hidden", false) })
	}, rowsAddr(h.bottom, max(h.bottom, h.lastRow)))
	if err != nil {
		return 0, err
	}
	drop := func(r1, r2 int) error {
		if r2 < r1 {
			return nil
		}
		return rangeCall(ws, rowsAddr(r1, r2), "Delete")
	}
	if first == 0 {
		err := drop(h.bottom+1, h.lastRow)
		h.lastRow = h.bottom
		return 0, err
	}
	if err := drop(last+1, h.lastRow); err != nil {
		return 0, err
	}
	if err := drop(h.bottom+1, first-1); err != nil { // 제목과 자료 사이의 빈 행
		return 0, err
	}
	h.lastRow = h.bottom + 1 + last - first
	return h.bottom + 1, nil
}

// dropShapes 는 자료 영역의 그림을 지우고, 남는 도형의 매크로 연결을 끊는다.
func dropShapes(ws *ole.IDispatch, bottom int) error {
	return with(ws, "Shapes", func(shapes *ole.IDispatch) error {
		for i := int(getNum(shapes, "Count")); i >= 1; i-- {
			with(shapes, "Item", func(s *ole.IDispatch) error {
				row := 0
				with(s, "TopLeftCell", func(c *ole.IDispatch) error { row = int(getNum(c, "Row")); return nil })
				if row > bottom {
					return call(s, "Delete")
				}
				if getStr(s, "OnAction") != "" {
					return put(s, "OnAction", "")
				}
				return nil
			}, i)
		}
		return nil
	})
}

// writeRows 는 새 행을 쓴다. dataRow 가 0 이면 기본 서식, 아니면 그 행의 서식을 쓴다.
func writeRows(wb, ws *ole.IDispatch, h *header, dataRow int, rows []OutRow) error {
	first, n := h.bottom+1, len(rows)
	if dataRow == 0 {
		if err := rangeCall(ws, rowsAddr(first, first+n-1), "ClearFormats"); err != nil {
			return err
		}
	} else if err := spreadFormat(ws, h, dataRow, n); err != nil {
		return err
	}

	dates, format := addr(first, h.cols[colDate], first+n-1, h.cols[colDate]), ""
	with(ws, "Range", func(c *ole.IDispatch) error { format = getStr(c, "NumberFormat"); return nil }, dates)
	if !isDateFormat(format) {
		if err := rangePut(ws, dates, "NumberFormat", "yyyy-mm-dd"); err != nil {
			return err
		}
	}

	// 열마다 한 번에 쓴다. 행마다 칸마다 엑셀을 부르면 수백 행에서 느리다.
	base1904 := getBool(wb, "Date1904")
	names := []string{colDate, colInfra, colGubun, colDetail, colWork, colUser, colDept, colNo} // 처리시간은 따로 쓴다
	grids := map[string][][]any{}
	marks := map[string][]int{}
	for _, name := range names {
		grids[name] = make([][]any, n)
	}
	for i, row := range rows {
		infra := row.Infra
		if strings.TrimSpace(infra) == "" && !row.Raw {
			infra = "OO"
		}
		values := map[string]string{
			colInfra: infra, colGubun: row.Gubun, colDetail: row.Detail,
			colWork: row.Work, colUser: row.User, colDept: row.Dept, colNo: row.No,
		}
		for _, name := range names {
			if name == colDate {
				if serial, ok := dateSerial(row.Date, base1904); ok {
					grids[name][i] = []any{serial}
					continue
				}
				if !row.Raw {
					values[name] = "" // 날짜를 읽지 못하면 확인 필요
				} else {
					values[name] = row.Date // 붙여넣은 글은 그대로 둔다
				}
			}
			s := values[name]
			mark := row.Unsure && (name == colGubun || name == colDetail || name == colWork)
			if row.Raw && strings.TrimSpace(s) == "" { // 빈 칸은 빈 채로 둔다. 빈 줄이 아니면 노랗게 한다
				if !row.blank() {
					marks[name] = append(marks[name], i)
				}
				grids[name][i] = []any{nil}
				if s != "" {
					grids[name][i] = []any{"'" + s}
				}
				continue
			}
			if strings.TrimSpace(s) == "" {
				s = needCheck
			}
			if mark || needsYellow(s) {
				marks[name] = append(marks[name], i)
			}
			// 앞의 작은따옴표는 "글로 저장" 표시다. 값에는 들어가지 않고, 수식·숫자·날짜로 바뀌지 않는다.
			grids[name][i] = []any{"'" + s}
		}
	}
	for _, name := range names {
		c := h.cols[name]
		if err := putBlock(ws, addr(first, c, first+n-1, c), "Value2", grids[name]); err != nil {
			return fmt.Errorf("%s 열의 값을 쓰지 못했습니다. 값이 너무 길지 않은지 확인하세요%s", name, comCode(err))
		}
		if err := markRows(ws, c, first, marks[name]); err != nil {
			return err
		}
	}
	return nil
}

// spreadFormat 은 과거 자료를 정확히 n 행으로 맞추고 첫 행의 서식만 남긴다.
// 첫 행과 마지막 행을 남기고 가운데를 늘리거나 줄여, 제목 위 합계 수식의 범위가 따라온다.
func spreadFormat(ws *ole.IDispatch, h *header, first, n int) error {
	old := h.lastRow - first + 1
	var err error
	switch {
	case old > n:
		err = rangeCall(ws, rowsAddr(first+1, first+old-n), "Delete")
	case old < n:
		err = rangeCall(ws, rowsAddr(first+1, first+n-old), "Insert")
	}
	if err != nil {
		return err
	}
	// 여러 행에 걸친 병합을 푼다. 한 행 안의 병합은 서식이므로 둔다.
	_, lastCol, err := usedEnd(ws)
	if err != nil {
		return err
	}
	for c := 1; c <= lastCol; c++ {
		high, err := mergedRows(ws, first, c)
		if err == nil && high > 1 {
			err = rangeCall(ws, addr(first, c, first, c), "UnMerge")
		}
		if err != nil {
			return err
		}
	}
	row := rowsAddr(first, first)
	for _, m := range []string{"ClearContents", "ClearComments", "ClearHyperlinks"} {
		if err := rangeCall(ws, row, m); err != nil {
			return err
		}
	}
	// 과거 첫 행이 이전 결과를 붙여 넣은 행이면 확인용 노란색이 남아 있다.
	for _, c := range h.cols {
		err := with(ws, "Range", func(cell *ole.IDispatch) error {
			return with(cell, "Interior", func(in *ole.IDispatch) error {
				if getNum(in, "Color") == yellow {
					return put(in, "Pattern", xlNone)
				}
				return nil
			})
		}, addr(first, c, first, c))
		if err != nil {
			return err
		}
	}
	if n == 1 {
		return nil
	}
	rest := rowsAddr(first+1, first+n-1)
	if err := rangeCall(ws, rest, "Clear"); err != nil { // 남은 병합과 서식을 없앤다
		return err
	}
	// 대상을 주면 사용자의 클립보드를 쓰지 않는다.
	return with(ws, "Range", func(dst *ole.IDispatch) error { return rangeCall(ws, row, "Copy", dst) }, rest)
}

// cleanBook 은 원본 파일을 가리키는 이름, 연결, 링크를 없앤다.
func cleanBook(wb, ws *ole.IDispatch, bottom int) error {
	if err := freezeNames(wb, ws, bottom); err != nil {
		return err
	}
	deleteAll(wb, "Names")
	deleteAll(wb, "Connections")
	// 링크 끊기는 수식을 값으로 바꾼다. 드롭다운과 조건부 서식의 링크는 남을 수 있어 그때만 지운다.
	for _, rule := range []string{"", "Validation", "FormatConditions"} {
		if rule != "" {
			with(ws, "Cells", func(c *ole.IDispatch) error {
				return with(c, rule, func(d *ole.IDispatch) error { return call(d, "Delete") })
			})
		}
		left := 0
		for kind := 1; kind <= 2; kind++ { // 1 엑셀 링크, 2 OLE 링크
			for _, name := range linkSources(wb, kind) {
				call(wb, "BreakLink", name, kind)
			}
			left += len(linkSources(wb, kind))
		}
		if left == 0 {
			return nil
		}
	}
	return errors.New("과거 업무량 파일과의 연결을 끊지 못했습니다. 다른 파일을 참조하지 않는 업무량 파일을 고르세요")
}

func linkSources(wb *ole.IDispatch, kind int) (out []string) {
	v, err := oleutil.CallMethod(wb, "LinkSources", kind)
	if err != nil {
		return nil
	}
	defer v.Clear()
	grid, _ := variantGrid(v)
	for _, line := range grid {
		for _, s := range line {
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func deleteAll(wb *ole.IDispatch, list string) {
	with(wb, list, func(l *ole.IDispatch) error {
		for i := int(getNum(l, "Count")); i >= 1; i-- {
			with(l, "Item", func(d *ole.IDispatch) error { return call(d, "Delete") }, i)
		}
		return nil
	})
}

// freezeNames 는 제목까지의 수식 중 이름을 쓰는 것을 값으로 바꾼다. 이름을 지우면 #NAME? 이 되기 때문이다.
func freezeNames(wb, ws *ole.IDispatch, bottom int) error {
	var names []string
	with(wb, "Names", func(l *ole.IDispatch) error {
		for i, n := 1, int(getNum(l, "Count")); i <= n; i++ {
			with(l, "Item", func(d *ole.IDispatch) error {
				s := getStr(d, "Name")
				if s = strings.ToLower(s[strings.LastIndex(s, "!")+1:]); s != "" {
					names = append(names, s)
				}
				return nil
			}, i)
		}
		return nil
	})
	if len(names) == 0 {
		return nil
	}
	_, cols, err := usedEnd(ws)
	if err != nil {
		return err
	}
	grid, err := readBlock(ws, "Formula", addr(1, 1, bottom, cols))
	if err != nil {
		return err
	}
	for r, line := range grid {
		for c, f := range line {
			f = strings.ToLower(f)
			if !strings.HasPrefix(f, "=") || !slices.ContainsFunc(names, func(n string) bool { return strings.Contains(f, n) }) {
				continue
			}
			err := with(ws, "Range", func(cell *ole.IDispatch) error {
				if !getBool(cell, "HasFormula") {
					return nil
				}
				switch v := getVal(cell, "Value2").(type) {
				case string:
					return put(cell, "Value2", "'"+v)
				case nil:
					return put(cell, "Value2", getStr(cell, "Text")) // 오류 값
				default:
					return put(cell, "Value2", v)
				}
			}, addr(r+1, c+1, r+1, c+1))
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// showTop 은 파일을 열었을 때 맨 위가 보이게 한다. 실패해도 결과에는 영향이 없다.
func showTop(wb, ws *ole.IDispatch) {
	rangeCall(ws, "A1", "Select")
	with(wb, "Windows", func(w *ole.IDispatch) error {
		put(w, "ScrollRow", 1)
		return put(w, "ScrollColumn", 1)
	}, 1)
}
